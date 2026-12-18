//go:build integration

package host

// Engine integration test: the real execb host, fx driver, durable Flow and
// River worker over a disposable PostgreSQL with a loopback Slack double.
// Proves Wait parking, TxApproval apply-once, revision bump, duplicate
// convergence, unauthorized refusal and stale-revision refusal.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/PithomLabs/miniapp-studio/runtime/fx"
	"github.com/PithomLabs/miniapp-studio/t1/durable"

	"github.com/PithomLabs/sprites/miniapp"
)

type slackDouble struct {
	mu       sync.Mutex
	ts       int
	hits     int
	postFail int
}

func (d *slackDouble) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d.mu.Lock()
		defer d.mu.Unlock()
		switch r.URL.Path {
		case "/chat.postMessage":
			if d.postFail > 0 {
				d.postFail--
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			d.hits++
			d.ts++
			fmt.Fprintf(w, `{"ok":true,"ts":"170000000%d.0001","channel":"C1","message":{"user":"U0CSXSKFW6T","bot_id":"B0CTF546RSM"}}`, d.ts)
		case "/conversations.history":
			fmt.Fprint(w, `{"ok":true,"has_more":false,"messages":[]}`)
		default:
			http.NotFound(w, r)
		}
	})
}

func (d *slackDouble) count() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.hits
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func TestApprovalApplyOnce(t *testing.T) {
	dsn, err := DSNFromEnv()
	if err != nil {
		t.Skipf("no disposable PostgreSQL DSN: %v", err)
	}
	double := &slackDouble{}
	srv := httptest.NewServer(double.handler())
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	engine, err := New(ctx, Config{DSN: dsn, SlackGatewayURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()

	approvalID := "apr-" + time.Now().UTC().Format("150405.000000")
	if _, err := engine.pool.Exec(ctx,
		`INSERT INTO approval_approvers (approval_id, principal) VALUES ($1, 'approver')`, approvalID); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.RunStart(ctx, miniapp.StartInput{
		ApprovalID: approvalID, SubjectID: "subj-1", Revision: 1,
		Digest: strings.Repeat("a", 64), ChannelID: "C1",
	}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the approval card", func() bool { return double.count() >= 1 })
	waitFor(t, "the approval binding", func() bool {
		var n int
		_ = engine.pool.QueryRow(ctx, `SELECT count(*) FROM miniapp_approval_bindings`).Scan(&n)
		return n > 0
	})

	// A stale decision is refused before delivery.
	if _, err := engine.RunDecide(ctx, "approver", miniapp.DecideInput{
		ApprovalID: approvalID, Decision: "approve", ExpectedRevision: 99, EventID: "p1-stale-1",
	}); err == nil {
		t.Fatal("stale revision accepted")
	}

	// An unauthorized principal is refused at ingress.
	if _, err := engine.RunDecide(ctx, "intruder", miniapp.DecideInput{
		ApprovalID: approvalID, Decision: "approve", ExpectedRevision: 1, EventID: "p1-intruder-1",
	}); err == nil {
		t.Fatal("unauthorized principal accepted")
	}

	// An allowlisted principal holding the DELIVERY permission but absent
	// from this approval's approvers is refused by the per-approval
	// authorizer. The fx grant is armed here, test-only, so the failure
	// cannot come from the framework permission layer.
	grantDelivery(t, engine, "approver2")
	_, err = engine.RunDecide(ctx, "approver2", miniapp.DecideInput{
		ApprovalID: approvalID, Decision: "approve", ExpectedRevision: 1, EventID: "p1-approver2-1",
	})
	if err == nil {
		t.Fatal("per-approval allowlist not enforced")
	}
	if !strings.Contains(err.Error(), "not an approver") {
		t.Fatalf("err = %v, want the per-approval allowlist denial", err)
	}
	if strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("err = %v, refused by the framework layer instead of the allowlist", err)
	}

	// The authorized decision resumes the Flow and applies once.
	if _, err := engine.RunDecide(ctx, "approver", miniapp.DecideInput{
		ApprovalID: approvalID, Decision: "approve", ExpectedRevision: 1, EventID: "p1-approve-1",
	}); err != nil {
		t.Fatal(err)
	}
	state, rev, err := engine.WaitState(ctx, approvalID)
	if err != nil {
		t.Fatal(err)
	}
	if state != "approved" || rev != 2 {
		t.Fatalf("state/revision = %s/%d, want approved/2", state, rev)
	}
	waitFor(t, "the final card", func() bool { return double.count() >= 2 })

	// A duplicate delivery converges: the command's logical key replays its
	// recorded result and nothing is applied a second time.
	out, err := engine.RunDecide(ctx, "approver", miniapp.DecideInput{
		ApprovalID: approvalID, Decision: "approve", ExpectedRevision: 1, EventID: "p1-approve-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if out != "delivered" {
		t.Fatalf("duplicate delivery = %q, want the recorded result", out)
	}
	if _, rev2, err := engine.WaitState(ctx, approvalID); err != nil || rev2 != rev {
		t.Fatalf("duplicate changed revision: %d -> %d (%v)", rev, rev2, err)
	}
	var deliveries int
	if err := engine.pool.QueryRow(ctx, `SELECT count(*) FROM approval_deliveries`).Scan(&deliveries); err != nil {
		t.Fatal(err)
	}
	if deliveries != 1 {
		t.Fatalf("delivery rows = %d, want 1", deliveries)
	}
}

// TestTimeoutEscalationDurable drives the real wait-expiry path: the deadline
// row is past, a River resume turn settles the Flow, and the host-owned
// escalation posts exactly once across retries.
func TestTimeoutEscalationDurable(t *testing.T) {
	dsn, err := DSNFromEnv()
	if err != nil {
		t.Skipf("no disposable PostgreSQL DSN: %v", err)
	}
	double := &slackDouble{}
	srv := httptest.NewServer(double.handler())
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	engine, err := New(ctx, Config{DSN: dsn, SlackGatewayURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()

	approvalID := "apr-exp-" + time.Now().UTC().Format("150405.000000")
	if _, err := engine.pool.Exec(ctx,
		`INSERT INTO approval_approvers (approval_id, principal) VALUES ($1, 'approver')`, approvalID); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.RunStart(ctx, miniapp.StartInput{
		ApprovalID: approvalID, SubjectID: "subj-exp", Revision: 1,
		Digest: strings.Repeat("b", 64), Risk: "low", ChannelID: "C1",
	}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the approval binding", func() bool {
		var n int
		_ = engine.pool.QueryRow(ctx, `SELECT count(*) FROM miniapp_approval_bindings`).Scan(&n)
		return n > 0
	})

	// Expire the wait row and drive the real durable turns (the same turn
	// driver the resume worker calls).
	if _, err := engine.pool.Exec(ctx, `UPDATE miniapp_wait_expiries SET due = now() - interval '1 minute'`); err != nil {
		t.Fatal(err)
	}
	workflowID := "approval-flow:" + approvalID
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		status, err := engine.WorkflowStatus(ctx, workflowID)
		if err == nil && (status == "failed" || status == "canceled") {
			break
		}
		derr := engine.host.DriveFlow(ctx, Tenant, workflowID)
		var busy *durable.BusyError
		if derr != nil && !errors.As(derr, &busy) {
			t.Fatalf("drive: %v", derr)
		}
		time.Sleep(200 * time.Millisecond)
	}

	posted, err := engine.EscalateIfExpired(ctx, approvalID)
	if err != nil {
		t.Fatal(err)
	}
	if !posted {
		t.Fatal("escalation not posted")
	}
	again, err := engine.EscalateIfExpired(ctx, approvalID)
	if err != nil {
		t.Fatal(err)
	}
	if again {
		t.Fatal("escalation posted twice on retry")
	}
	if got := double.count(); got != 2 { // approval card + one escalation
		t.Fatalf("slack cards = %d, want 2", got)
	}
}

// TestIngressAppliesThroughEngine proves the P2 path: one signed Slack
// interaction is verified, mapped to a principal and delivered through the
// decide command into the durable workflow.
func TestIngressAppliesThroughEngine(t *testing.T) {
	dsn, err := DSNFromEnv()
	if err != nil {
		t.Skipf("no disposable PostgreSQL DSN: %v", err)
	}
	double := &slackDouble{}
	srv := httptest.NewServer(double.handler())
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	sc := ServiceConfig{
		DSN: dsn, SigningSecret: "it-secret", TeamID: "T1", ChannelID: "C1",
		BotGatewayURL: srv.URL, Principals: map[string]string{"U1": "approver"},
		Approvers: []string{"approver"}, Addr: ":0",
	}
	engine, err := NewService(ctx, sc)
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()

	approvalID := "apr-ing-" + time.Now().UTC().Format("150405.000000")
	if _, err := engine.pool.Exec(ctx,
		`INSERT INTO approval_approvers (approval_id, principal) VALUES ($1, 'approver')`, approvalID); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.RunStart(ctx, miniapp.StartInput{
		ApprovalID: approvalID, SubjectID: "subj-ing", Revision: 1,
		Digest: strings.Repeat("c", 64), Risk: "low", ChannelID: "C1",
	}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the approval binding", func() bool {
		var n int
		_ = engine.pool.QueryRow(ctx, `SELECT count(*) FROM miniapp_approval_bindings WHERE flow_key = $1`,
			"approval-flow:"+approvalID).Scan(&n)
		return n > 0
	})

	handler := engine.ServiceHandler(sc)
	payload := fmt.Sprintf(`{"type":"block_actions","team":{"id":"T1"},"channel":{"id":"C1"},"user":{"id":"U1"},"actions":[{"action_id":"approve","value":%q,"action_ts":"1700000000.0001"}]}`, approvalID)
	body := url.Values{"payload": {payload}}.Encode()
	ts, sig := sign("it-secret", time.Now(), body)
	req := httptest.NewRequest(http.MethodPost, "/slack/interactions", strings.NewReader(body))
	req.Header.Set("X-Slack-Request-Timestamp", ts)
	req.Header.Set("X-Slack-Signature", sig)
	rec := httptest.NewRecorder()
	started := time.Now()
	handler.ServeHTTP(rec, req)
	elapsed := time.Since(started)
	if rec.Code != http.StatusOK {
		t.Fatalf("ingress status = %d: %s", rec.Code, rec.Body.String())
	}
	// Real-database acknowledgement measurement: verify + tx + durable
	// delivery must stay inside the three-second Slack budget.
	if elapsed > 3*time.Second {
		t.Fatalf("acknowledgement took %s with the real engine, budget is 3s", elapsed)
	}
	state, rev, err := engine.WaitState(ctx, approvalID)
	if err != nil {
		t.Fatal(err)
	}
	if state != "approved" || rev != 2 {
		t.Fatalf("state/revision = %s/%d, want approved/2", state, rev)
	}
}

// TestEscalationDeliveryGuarantees covers the durable at-least-once contract:
// a failed post is retryable, concurrent callers post once, and a crashed
// lease is recovered by the durable retry driver.
func TestEscalationDeliveryGuarantees(t *testing.T) {
	dsn, err := DSNFromEnv()
	if err != nil {
		t.Skipf("no disposable PostgreSQL DSN: %v", err)
	}
	double := &slackDouble{}
	srv := httptest.NewServer(double.handler())
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	engine, err := New(ctx, Config{DSN: dsn, SlackGatewayURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()

	seed := func(id string) { seedExpiredApproval(t, ctx, engine, id) }

	id := "apr-esc-" + time.Now().UTC().Format("150405.000000")
	seed(id)

	// 1. A failed post is surfaced and stays retryable (never a lost row).
	double.postFail = 1
	if posted, err := engine.EscalateIfExpired(ctx, id); err == nil || posted {
		t.Fatalf("first post: posted=%v err=%v, want a surfaced failure", posted, err)
	}
	// 2. Concurrent retries post exactly once.
	var wg sync.WaitGroup
	var posted int32
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := engine.EscalateIfExpired(ctx, id)
			if err == nil && ok {
				atomic.AddInt32(&posted, 1)
			}
		}()
	}
	wg.Wait()
	if posted != 1 {
		t.Fatalf("concurrent posts = %d, want 1", posted)
	}
	if posted, err := engine.EscalateIfExpired(ctx, id); err != nil || posted {
		t.Fatalf("posted row re-posted: posted=%v err=%v", posted, err)
	}
	if got := double.count(); got != 1 {
		t.Fatalf("cards = %d, want 1", got)
	}

	// 3. Crash recovery: a pending lease left by a dead process is retried by
	// the durable River driver.
	id2 := id + "-crash"
	seed(id2)
	if _, err := engine.pool.Exec(ctx, `INSERT INTO approval_escalations
(approval_id, revision, state, lease_until) VALUES ($1, 1, 'pending', now() - interval '1 minute')`, id2); err != nil {
		t.Fatal(err)
	}
	n, err := engine.RecoverPendingEscalations(ctx)
	if err != nil || n != 1 {
		t.Fatalf("recovered = %d err=%v, want 1", n, err)
	}
	waitFor(t, "the recovered escalation", func() bool {
		var state string
		_ = engine.pool.QueryRow(ctx, `SELECT state FROM approval_escalations WHERE approval_id = $1`, id2).Scan(&state)
		return state == "posted"
	})
	if got := double.count(); got != 2 {
		t.Fatalf("cards = %d, want 2 (one per expired approval)", got)
	}
}

// grantDelivery is test-only: it arms the K3 delivery permission for one
// principal without touching the production grant wiring.
func grantDelivery(t *testing.T, e *Engine, principal string) {
	t.Helper()
	grants, err := fx.NewGrantStore(e.pool)
	if err != nil {
		t.Fatal(err)
	}
	if err := grants.Grant(context.Background(), Tenant, principal, "op:approval.request", "approval.decide"); err != nil {
		t.Fatal(err)
	}
}

// TestEscalationDeadLetter proves the bounded retry contract: after
// MaxEscalationAttempts failed posts the row is dead-lettered with its error,
// and no further attempt posts.
func TestEscalationDeadLetter(t *testing.T) {
	dsn, err := DSNFromEnv()
	if err != nil {
		t.Skipf("no disposable PostgreSQL DSN: %v", err)
	}
	double := &slackDouble{}
	srv := httptest.NewServer(double.handler())
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	engine, err := New(ctx, Config{DSN: dsn, SlackGatewayURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()

	id := "apr-dead-" + time.Now().UTC().Format("150405.000000")
	seedExpiredApproval(t, ctx, engine, id)
	double.postFail = MaxEscalationAttempts
	for i := 0; i < MaxEscalationAttempts; i++ {
		if _, err := engine.EscalateIfExpired(ctx, id); err == nil {
			t.Fatalf("attempt %d: post failure not surfaced", i+1)
		}
	}
	escalations, err := engine.Escalations(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var found *Escalation
	for i := range escalations {
		if escalations[i].ApprovalID == id {
			found = &escalations[i]
		}
	}
	if found == nil || found.State != "dead" || found.Attempts < MaxEscalationAttempts || found.LastError == "" {
		t.Fatalf("escalation = %+v, want dead with attempts and error", found)
	}
	if posted, err := engine.EscalateIfExpired(ctx, id); err != nil || posted {
		t.Fatalf("dead row re-posted: posted=%v err=%v", posted, err)
	}
	if got := double.count(); got != 0 {
		t.Fatalf("cards = %d, want 0 (every post failed)", got)
	}
}

// TestRestartRecoveryAfterCrash proves the periodic sweep recovers a pending
// escalation left by a dead process once the service starts again.
func TestRestartRecoveryAfterCrash(t *testing.T) {
	dsn, err := DSNFromEnv()
	if err != nil {
		t.Skipf("no disposable PostgreSQL DSN: %v", err)
	}
	double := &slackDouble{}
	srv := httptest.NewServer(double.handler())
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	// A crashed process leaves a pending lease behind.
	first, err := New(ctx, Config{DSN: dsn, SlackGatewayURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	id := "apr-restart-" + time.Now().UTC().Format("150405.000000")
	seedExpiredApproval(t, ctx, first, id)
	if _, err := first.pool.Exec(ctx, `INSERT INTO approval_escalations
(approval_id, revision, state, lease_until, attempts) VALUES ($1, 1, 'pending', now() - interval '1 minute', 1)`, id); err != nil {
		t.Fatal(err)
	}
	first.Close()

	// The production service starts: its periodic sweep (RunOnStart) recovers it.
	service, err := NewService(ctx, ServiceConfig{
		DSN: dsn, SigningSecret: "s", TeamID: "T1", ChannelID: "C1",
		BotGatewayURL: srv.URL, Principals: map[string]string{"U1": "owner"},
		Approvers: []string{"owner"}, Addr: ":0",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	waitFor(t, "the sweep to recover the escalation", func() bool {
		var state string
		_ = service.pool.QueryRow(ctx, `SELECT state FROM approval_escalations WHERE approval_id = $1`, id).Scan(&state)
		return state == "posted"
	})
	if got := double.count(); got != 1 {
		t.Fatalf("cards = %d, want exactly 1", got)
	}

	// Graceful shutdown is idempotent.
	service.Close()
	service.Close()
}

// seedExpiredApproval writes the rows escalateOnce reads: a pending approval,
// an expired wait and a settled (failed) Flow.
func seedExpiredApproval(t *testing.T, ctx context.Context, engine *Engine, id string) {
	t.Helper()
	if _, err := engine.pool.Exec(ctx, `INSERT INTO approval_requests
(approval_id, exec_ref, signal, subject_id, subject_revision, subject_digest, channel_id, state)
VALUES ($1, 'v1:seed', 'approval.decision', $1, 1, $2, 'C1', 'pending')`, id, strings.Repeat("d", 64)); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.pool.Exec(ctx, `INSERT INTO miniapp_wait_expiries
(tenant_id, operation, flow_key, signal, due) VALUES ($1, 'approval.request', $2, 'approval.decision', now() - interval '1 minute')`,
		Tenant, "approval-flow:"+id); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.pool.Exec(ctx, `INSERT INTO durable_workflows
(tenant_id, id, kind, version, status, next_step, attempts, input)
VALUES ($1, $2, 'approval.request', '1', 'failed', 0, 0, '\x')`, Tenant, "approval-flow:"+id); err != nil {
		t.Fatal(err)
	}
}

// TestCreateApprovalConverges proves the Owner-controlled creation harness: a
// second start for the same subject returns the first execution and creates no
// second approval or approver set.
func TestCreateApprovalConverges(t *testing.T) {
	dsn, err := DSNFromEnv()
	if err != nil {
		t.Skipf("no disposable PostgreSQL DSN: %v", err)
	}
	double := &slackDouble{}
	srv := httptest.NewServer(double.handler())
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	engine, err := New(ctx, Config{DSN: dsn, SlackGatewayURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()

	subject := "subj-create-" + time.Now().UTC().Format("150405.000000")
	first := CreateApprovalInput{
		ApprovalID: "apr-create-1-" + subject, SubjectID: subject, Revision: 1,
		Digest: strings.Repeat("f", 64), Risk: "low", ChannelID: "C1", AllowedChannel: "C1", Approvers: []string{"approver"},
	}
	ref1, created, err := engine.CreateApproval(ctx, first)
	if err != nil || !created {
		t.Fatalf("first create: created=%v err=%v", created, err)
	}
	second := first
	second.ApprovalID = "apr-create-2-" + subject
	ref2, created, err := engine.CreateApproval(ctx, second)
	if err != nil {
		t.Fatal(err)
	}
	if created {
		t.Fatal("duplicate start created a second approval")
	}
	if ref2 != ref1 {
		t.Fatalf("exec refs differ: %s vs %s", ref1, ref2)
	}
	var approvals, approvers int
	if err := engine.pool.QueryRow(ctx, `SELECT count(*) FROM approval_requests WHERE subject_id = $1`, subject).Scan(&approvals); err != nil {
		t.Fatal(err)
	}
	if err := engine.pool.QueryRow(ctx, `SELECT count(*) FROM approval_approvers WHERE approval_id = $1`, first.ApprovalID).Scan(&approvers); err != nil {
		t.Fatal(err)
	}
	if approvals != 1 || approvers != 1 {
		t.Fatalf("approvals=%d approvers=%d, want 1/1", approvals, approvers)
	}
}

// TestCreateApprovalApproverUpdates proves FR-3: repeated starts merge
// approvers idempotently and never change approval identity or state.
func TestCreateApprovalApproverUpdates(t *testing.T) {
	dsn, err := DSNFromEnv()
	if err != nil {
		t.Skipf("no disposable PostgreSQL DSN: %v", err)
	}
	double := &slackDouble{}
	srv := httptest.NewServer(double.handler())
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	engine, err := New(ctx, Config{DSN: dsn, SlackGatewayURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()

	subject := "subj-upd-" + time.Now().UTC().Format("150405.000000")
	base := CreateApprovalInput{
		ApprovalID: "apr-upd-1-" + subject, SubjectID: subject, Revision: 1,
		Digest: strings.Repeat("a", 64), Risk: "low", ChannelID: "C1",
		AllowedChannel: "C1", Approvers: []string{"alice"},
	}
	ref1, created, err := engine.CreateApproval(ctx, base)
	if err != nil || !created {
		t.Fatalf("first: created=%v err=%v", created, err)
	}
	second := base
	second.ApprovalID = "apr-upd-2-" + subject
	second.Approvers = []string{"alice", "bob"}
	ref2, created, err := engine.CreateApproval(ctx, second)
	if err != nil {
		t.Fatal(err)
	}
	if created || ref2 != ref1 {
		t.Fatalf("repeat: created=%v ref=%s, want converged %s", created, ref2, ref1)
	}
	// A repeat that names only alice preserves bob and never duplicates.
	third := second
	third.Approvers = []string{"alice"}
	if _, _, err := engine.CreateApproval(ctx, third); err != nil {
		t.Fatal(err)
	}
	// Duplicate names in one call stay one row.
	fourth := third
	fourth.Approvers = []string{"alice", "alice", "bob"}
	if _, _, err := engine.CreateApproval(ctx, fourth); err != nil {
		t.Fatal(err)
	}

	var approvers int
	if err := engine.pool.QueryRow(ctx, `SELECT count(*) FROM approval_approvers WHERE approval_id = $1`, base.ApprovalID).Scan(&approvers); err != nil {
		t.Fatal(err)
	}
	if approvers != 2 {
		t.Fatalf("approvers = %d, want 2 (alice, bob merged)", approvers)
	}
	var storedID, storedRef, state string
	var revision int64
	if err := engine.pool.QueryRow(ctx, `SELECT approval_id, exec_ref, state, subject_revision FROM approval_requests WHERE subject_id = $1`, subject).
		Scan(&storedID, &storedRef, &state, &revision); err != nil {
		t.Fatal(err)
	}
	if storedID != base.ApprovalID || storedRef != ref1 || state != "pending" || revision != 1 {
		t.Fatalf("identity/state changed: id=%s ref=%s state=%s rev=%d", storedID, storedRef, state, revision)
	}
}

// TestCreateApprovalChannelMismatch proves FR-4: a channel other than the
// configured ingress channel cannot create an approval ingress would reject.
func TestCreateApprovalChannelMismatch(t *testing.T) {
	dsn, err := DSNFromEnv()
	if err != nil {
		t.Skipf("no disposable PostgreSQL DSN: %v", err)
	}
	double := &slackDouble{}
	srv := httptest.NewServer(double.handler())
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	engine, err := New(ctx, Config{DSN: dsn, SlackGatewayURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()

	subject := "subj-chan-" + time.Now().UTC().Format("150405.000000")
	if _, _, err := engine.CreateApproval(ctx, CreateApprovalInput{
		ApprovalID: "apr-chan-" + subject, SubjectID: subject, Revision: 1,
		Digest: strings.Repeat("b", 64), Risk: "low", ChannelID: "C-other",
		AllowedChannel: "C1", Approvers: []string{"approver"},
	}); err == nil {
		t.Fatal("mismatched channel accepted")
	}
	if _, _, err := engine.CreateApproval(ctx, CreateApprovalInput{
		ApprovalID: "apr-chan2-" + subject, SubjectID: subject, Revision: 1,
		Digest: strings.Repeat("b", 64), Risk: "low", ChannelID: "C1",
		AllowedChannel: "", Approvers: []string{"approver"},
	}); err == nil {
		t.Fatal("empty allowed channel accepted")
	}
	var n int
	if err := engine.pool.QueryRow(ctx, `SELECT count(*) FROM approval_requests WHERE subject_id = $1`, subject).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("approval rows = %d, want 0", n)
	}
}
