//go:build integration

package host

// Engine integration test: the real execb host, fx driver, durable Flow and
// River worker over a disposable PostgreSQL with a loopback Slack double.
// Proves Wait parking, TxApproval apply-once, revision bump, duplicate
// convergence, unauthorized refusal and stale-revision refusal.

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"pithom.dev/slack-approvals/miniapp"
)

type slackDouble struct {
	mu   sync.Mutex
	ts   int
	hits int
}

func (d *slackDouble) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d.mu.Lock()
		defer d.mu.Unlock()
		switch r.URL.Path {
		case "/chat.postMessage":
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
