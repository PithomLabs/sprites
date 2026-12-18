// Package host composes the P1 approval executor: the Miniapp Studio runtime
// (execa, fx, execb, the durable runtime) plus the Slack Bot capability. It is
// deployment wiring, never Miniapp business logic.
package host

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"

	"github.com/PithomLabs/miniapp-studio/kernel/audit"
	"github.com/PithomLabs/miniapp-studio/kernel/authz"
	"github.com/PithomLabs/miniapp-studio/kernel/minirun"
	kpgstore "github.com/PithomLabs/miniapp-studio/kernel/pgstore"
	"github.com/PithomLabs/miniapp-studio/kernel/retry"
	"github.com/PithomLabs/miniapp-studio/runtime/execa"
	"github.com/PithomLabs/miniapp-studio/runtime/execb"
	"github.com/PithomLabs/miniapp-studio/runtime/fx"
	sdk "github.com/PithomLabs/miniapp-studio/sdk"
	"github.com/PithomLabs/miniapp-studio/sdk/policy"
	"github.com/PithomLabs/miniapp-studio/t1/durable"
	t1river "github.com/PithomLabs/miniapp-studio/t1/river"

	"github.com/PithomLabs/sprites/miniapp"
	slackpoc "pithom.dev/slack-poc/miniapp"
)

const (
	Tenant    = "poc"
	Requester = "requester"
	Approver  = "approver"
)

// Config is the host wiring input.
type Config struct {
	DSN             string
	SlackGatewayURL string
}

// ConfigFromEnv reads POC_DB_DSN_FILE (or TEST_DATABASE_URL) and
// SLACK_BOT_GATEWAY_URL.
func ConfigFromEnv() (Config, error) {
	dsn, err := DSNFromEnv()
	if err != nil {
		return Config{}, err
	}
	return Config{
		DSN:             dsn,
		SlackGatewayURL: strings.TrimSuffix(os.Getenv("SLACK_BOT_GATEWAY_URL"), "/"),
	}, nil
}

// DSNFromEnv resolves the database DSN without printing it.
func DSNFromEnv() (string, error) {
	if f := os.Getenv("POC_DB_DSN_FILE"); f != "" {
		raw, err := os.ReadFile(f)
		if err != nil {
			return "", fmt.Errorf("host: read POC_DB_DSN_FILE: %w", err)
		}
		if dsn := strings.TrimSpace(string(raw)); dsn != "" {
			return dsn, nil
		}
		return "", errors.New("host: POC_DB_DSN_FILE is empty")
	}
	if dsn := os.Getenv("TEST_DATABASE_URL"); dsn != "" {
		return dsn, nil
	}
	return "", errors.New("host: no database DSN (set POC_DB_DSN_FILE or TEST_DATABASE_URL)")
}

// Engine is one composed P1 runtime.
type Engine struct {
	pool      *pgxpool.Pool
	k6        *kpgstore.Store
	host      *execb.Host
	store     *durable.PGStore
	river     t1river.Runner
	exec      *execa.Executor
	slackConn *fx.Conn
	enqueue   *river.Client[pgx.Tx]
	mu        sync.Mutex
	closed    bool
}

// New composes the runtime over a disposable PostgreSQL and creates the POC
// tables.
// composeOptions separates test bootstrap from production composition.
type composeOptions struct {
	// truncate enables the destructive test reset; production never sets it.
	truncate bool
	// fxApprovers receive the effect-delivery grant for approval.decide.
	fxApprovers []string
	// staticSubjects receive the ingress permission in the static policy.
	staticSubjects []string
	// sweep arms the periodic escalation recovery job (production).
	sweep bool
	// requirePG18 refuses a database that is not PostgreSQL 18 (production).
	requirePG18 bool
	// maxConns bounds the connection pool (0 keeps pgx defaults).
	maxConns int
}

// New composes the TEST runtime: destructive reset and test principals.
func New(ctx context.Context, cfg Config) (*Engine, error) {
	return compose(ctx, cfg.DSN, cfg.SlackGatewayURL, composeOptions{
		truncate:       true,
		fxApprovers:    []string{Approver},
		staticSubjects: []string{Approver, "approver2"},
	})
}

// compose builds the runtime. Bootstrap behavior is explicit: production never
// truncates, seeds or drops.
func compose(ctx context.Context, dsn, slackGatewayURL string, opts composeOptions) (*Engine, error) {
	if slackGatewayURL == "" {
		return nil, errors.New("host: SLACK_BOT_GATEWAY_URL required")
	}
	poolCfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("host: pool config: %w", err)
	}
	if opts.maxConns > 0 {
		poolCfg.MaxConns = int32(opts.maxConns)
	}
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("host: pool: %w", err)
	}
	if opts.requirePG18 {
		if err := requirePostgres18(ctx, pool); err != nil {
			pool.Close()
			return nil, err
		}
	}
	fail := func(err error) (*Engine, error) {
		pool.Close()
		return nil, err
	}
	if err := migrateRiver(ctx, pool); err != nil {
		return fail(err)
	}
	k6, err := kpgstore.Open(ctx, dsn)
	if err != nil {
		return fail(fmt.Errorf("host: kernel store: %w", err))
	}
	if err := k6.Migrate(ctx); err != nil {
		k6.Close()
		return fail(fmt.Errorf("host: kernel migrate: %w", err))
	}
	if _, err := durable.MigrateUp(ctx, pool); err != nil {
		k6.Close()
		return fail(fmt.Errorf("host: durable migrate: %w", err))
	}
	for _, m := range []func(context.Context, *pgxpool.Pool) error{
		execa.MigrateTestDB, fx.MigrateTestDB, execb.MigrateTestDB,
	} {
		if err := m(ctx, pool); err != nil {
			k6.Close()
			return fail(err)
		}
	}
	if err := createPOCTables(ctx, pool); err != nil {
		k6.Close()
		return fail(err)
	}
	if opts.truncate {
		for _, tbl := range []string{"miniapp_command_results", "miniapp_job_intake", "miniapp_start_attribution",
			"river_job", "kernel_audit_events", "kernel_idempotency", "kernel_effects", "kernel_attempts",
			"kernel_receipts", "miniapp_effect_attempt_authz", "miniapp_effect_grants", "miniapp_step_markers",
			"durable_workflows", "durable_steps", "durable_signals", "miniapp_exec_refs",
			"miniapp_delivery_identities", "miniapp_approval_bindings", "miniapp_approval_accepts",
			"miniapp_version_adoptions", "miniapp_wait_expiries",
			"approval_requests", "approval_approvers", "approval_deliveries", "approval_decisions", "approval_escalations"} {
			if _, err := pool.Exec(ctx, `TRUNCATE `+tbl); err != nil {
				k6.Close()
				return fail(fmt.Errorf("host: truncate %s: %w", tbl, err))
			}
		}
	}

	grants, err := fx.NewGrantStore(pool)
	if err != nil {
		k6.Close()
		return fail(err)
	}
	if err := grants.Grant(ctx, Tenant, Requester, "op:approval.request", "approval.request"); err != nil {
		k6.Close()
		return fail(err)
	}
	for _, a := range opts.fxApprovers {
		if err := grants.Grant(ctx, Tenant, a, "op:approval.request", "approval.decide"); err != nil {
			k6.Close()
			return fail(err)
		}
	}
	stores := &minirun.Stores{Idempotency: k6.Idempotency(), Journal: k6.Journal(),
		Receipts: k6.Receipts(), Audit: k6.Sink(), Authz: grants, Atomic: k6}
	driver, err := fx.NewDriver(stores, pool, grants, policy.Default(), retry.Policy{
		MaxAttempts: 4, InitialBackoff: time.Millisecond, Multiplier: 1, MaxBackoff: 10 * time.Millisecond,
	})
	if err != nil {
		k6.Close()
		return fail(err)
	}
	driver.Sleep = func(context.Context, time.Duration) error { return nil }
	host, err := execb.NewHost(driver, pool, k6.Idempotency(), policy.Default())
	if err != nil {
		k6.Close()
		return fail(err)
	}
	host.BindGrants(grants)
	enqueueClient, err := river.NewClient(riverpgxv5.New(pool), &river.Config{})
	if err != nil {
		k6.Close()
		return fail(err)
	}
	slackConn, err := fx.NewConn(&http.Client{Timeout: 10 * time.Second}, slackGatewayURL, 1<<20)
	if err != nil {
		k6.Close()
		return fail(err)
	}
	if err := execb.BindCapability(host, slackpoc.BotPostCapability(), slackpoc.BotPostDeclaration(), slackConn); err != nil {
		k6.Close()
		return fail(err)
	}

	dstore, err := durable.NewPGStore(pool)
	if err != nil {
		k6.Close()
		return fail(err)
	}
	auditSink := &audit.Memory{}
	rt, err := durable.NewRuntime(durable.Config{
		Store: dstore, Claims: k6.Idempotency(), Audit: auditSink, Receipts: k6.Receipts(),
		ClaimTTL:      time.Second,
		EnqueueResume: host.EnqueueResumeFor(enqueueClient),
	})
	if err != nil {
		k6.Close()
		return fail(err)
	}
	host.BindFlowRuntime(rt, dstore, auditSink)
	if err := execb.BindFlow(host, miniapp.App, execb.FlowBinding[miniapp.FlowInput, string]{
		Ref: miniapp.FlowRef, Spec: miniapp.FlowSpec(), Manifest: ApprovalFlowManifest(), Handler: miniapp.RunFlow,
	}); err != nil {
		k6.Close()
		return fail(err)
	}
	def, err := host.DefinitionFor("approval.request")
	if err != nil {
		k6.Close()
		return fail(err)
	}
	if err := rt.Register(def); err != nil {
		k6.Close()
		return fail(err)
	}
	if err := execb.BindApproval(host, "approval.request", execb.ApprovalBinding[miniapp.FlowInput, string, miniapp.SubjectView]{
		Name: miniapp.ApprovalSignal, Permission: "approval.decide",
		Binder: miniapp.BindApprovalSubject, Authorize: miniapp.AuthorizeDecision,
		Expiry: miniapp.ApprovalExpiry,
	}); err != nil {
		k6.Close()
		return fail(err)
	}

	host.BindRiverClient(enqueueClient)
	exec, err := execa.New(execa.Config{
		Pool: pool, Pol: policy.Default(), App: miniapp.App, River: enqueueClient,
		Auth: authz.NewStaticPolicy(policyGrants(opts.staticSubjects)),
		Deliver: func(tx pgx.Tx, tenant, principal string) sdk.DeliverHook {
			return host.DeliverHookFor(tx, enqueueClient, tenant, principal)
		},
	})
	if err != nil {
		k6.Close()
		return fail(err)
	}
	if err := execa.BindFlow(exec, miniapp.FlowRef, miniapp.FlowSpec()); err != nil {
		k6.Close()
		return fail(err)
	}

	flowWorker, err := execb.NewFlowWorker(host, pool)
	if err != nil {
		k6.Close()
		return fail(err)
	}
	workers := river.NewWorkers()
	river.AddWorker(workers, flowWorker)
	river.AddWorker(workers, &t1river.ResumeWorker{Runtime: host.DurableRuntimeForRiver()})
	river.AddWorker(workers, &escalationWorker{run: func(ctx context.Context, approvalID string) (bool, error) {
		return escalateOnce(ctx, pool, slackConn, approvalID)
	}})
	if opts.sweep {
		river.AddWorker(workers, &sweepWorker{run: func(ctx context.Context) (int, error) {
			return recoverPending(ctx, pool, enqueueClient)
		}})
	}
	runner, err := t1river.NewRunner(pool, t1river.Config{
		Queues: map[string]river.QueueConfig{
			"default":          {MaxWorkers: 2},
			execa.QueueFlows:   {MaxWorkers: 2},
			execb.QueueResumes: {MaxWorkers: 2},
		},
		Workers:  workers,
		Auth:     pocTenantAuth{},
		Claims:   k6.Idempotency(),
		LeaseTTL: time.Minute,
		Periodic: periodicJobs(opts.sweep),
	})
	if err != nil {
		k6.Close()
		return fail(err)
	}
	if err := runner.Start(ctx); err != nil {
		k6.Close()
		return fail(err)
	}
	return &Engine{pool: pool, k6: k6, host: host, store: dstore, river: runner, exec: exec,
		slackConn: slackConn, enqueue: enqueueClient}, nil
}

// Close stops delivery and releases the database.
func (e *Engine) Close() {
	if e == nil {
		return
	}
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	e.closed = true
	e.mu.Unlock()
	if e.river != nil {
		_ = e.river.Stop(context.Background())
	}
	if e.k6 != nil {
		e.k6.Close()
	}
	if e.pool != nil {
		e.pool.Close()
	}
}

// RunStart invokes the Class A start command.
func (e *Engine) RunStart(ctx context.Context, in miniapp.StartInput) (string, error) {
	op := execa.CommandOp[miniapp.StartInput, string]{Ref: miniapp.StartRef, Spec: miniapp.StartSpec(), Handler: miniapp.Start}
	return execa.InvokeCommand(ctx, e.exec, op, Tenant, Requester, in)
}

// RunDecide invokes the Class A decision command as principal.
func (e *Engine) RunDecide(ctx context.Context, principal string, in miniapp.DecideInput) (string, error) {
	op := execa.CommandOp[miniapp.DecideInput, string]{Ref: miniapp.DecideRef, Spec: miniapp.DecideSpec(), Handler: miniapp.Decide}
	return execa.InvokeCommand(ctx, e.exec, op, Tenant, principal, in)
}

// WaitState polls the approval row until it leaves pending (or times out).
func (e *Engine) WaitState(ctx context.Context, approvalID string) (string, int64, error) {
	deadline := time.Now().Add(90 * time.Second)
	for {
		var state string
		var rev int64
		err := e.pool.QueryRow(ctx, `SELECT state, subject_revision FROM approval_requests WHERE approval_id = $1`, approvalID).Scan(&state, &rev)
		if err == nil && state != "pending" {
			return state, rev, nil
		}
		if time.Now().After(deadline) {
			return state, rev, fmt.Errorf("host: approval %s stayed %q", approvalID, state)
		}
		select {
		case <-ctx.Done():
			return "", 0, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func createPOCTables(ctx context.Context, pool *pgxpool.Pool) error {
	for _, ddl := range []string{
		`CREATE TABLE IF NOT EXISTS approval_requests (
			approval_id TEXT PRIMARY KEY,
			exec_ref TEXT NOT NULL,
			signal TEXT NOT NULL,
			subject_id TEXT NOT NULL,
			subject_revision BIGINT NOT NULL,
			subject_digest TEXT NOT NULL,
			channel_id TEXT NOT NULL,
			state TEXT NOT NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT now())`,
		`CREATE UNIQUE INDEX IF NOT EXISTS approval_requests_subject ON approval_requests (subject_id)`,
		`CREATE TABLE IF NOT EXISTS approval_approvers (
			approval_id TEXT NOT NULL,
			principal TEXT NOT NULL,
			PRIMARY KEY (approval_id, principal))`,
		`CREATE TABLE IF NOT EXISTS approval_deliveries (
			approval_id TEXT NOT NULL,
			event_id TEXT NOT NULL,
			delivered_at TIMESTAMPTZ NOT NULL DEFAULT now(),
			PRIMARY KEY (approval_id, event_id))`,
		`CREATE TABLE IF NOT EXISTS approval_escalations (
			approval_id TEXT NOT NULL,
			revision BIGINT NOT NULL,
			state TEXT NOT NULL DEFAULT 'pending',
			lease_until TIMESTAMPTZ,
			attempts INT NOT NULL DEFAULT 0,
			posted_ts TEXT NOT NULL DEFAULT '',
			last_error TEXT NOT NULL DEFAULT '',
			created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
			PRIMARY KEY (approval_id, revision))`,
		`CREATE TABLE IF NOT EXISTS approval_decisions (
			approval_id TEXT NOT NULL,
			event_id TEXT NOT NULL,
			decision TEXT NOT NULL,
			applied_revision BIGINT NOT NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
			PRIMARY KEY (approval_id, event_id))`,
	} {
		if _, err := pool.Exec(ctx, ddl); err != nil {
			return fmt.Errorf("host: create POC tables: %w", err)
		}
	}
	return nil
}

func migrateRiver(ctx context.Context, pool *pgxpool.Pool) error {
	m, err := rivermigrate.New(riverpgxv5.New(pool), nil)
	if err != nil {
		return fmt.Errorf("host: river migrate: %w", err)
	}
	if _, err := m.Migrate(ctx, rivermigrate.DirectionUp, nil); err != nil {
		return fmt.Errorf("host: river migrate: %w", err)
	}
	return nil
}

// pocTenantAuth accepts the POC tenant only.
type pocTenantAuth struct{}

func (pocTenantAuth) VerifyTenant(_ context.Context, tenant string) error {
	if tenant == Tenant {
		return nil
	}
	return t1river.ErrTenantUnknown
}

// EnqueueResume inserts one durable-resume job through the framework's River
// topology (the same path delivery uses).
func (e *Engine) EnqueueResume(ctx context.Context, workflowID string) error {
	_, err := e.enqueue.Insert(ctx, &t1river.ResumeArgs{
		TenantArgs: t1river.TenantArgs{TenantID: Tenant},
		WorkflowID: workflowID,
	}, &river.InsertOpts{Queue: execb.QueueResumes})
	return err
}

// WorkflowStatus reads the durable workflow status.
func (e *Engine) WorkflowStatus(ctx context.Context, workflowID string) (string, error) {
	var status string
	err := e.pool.QueryRow(ctx, `SELECT status FROM durable_workflows WHERE tenant_id = $1 AND id = $2`, Tenant, workflowID).Scan(&status)
	return status, err
}

// EscalateIfExpired posts one escalation card for an expired, still pending
// approval whose Flow has settled. Delivery is durable and at-least-once: a
// lease-guarded pending row is claimed, the post runs, success records
// posted, failure releases the lease so a retry can post again. Duplicates
// are possible only when Slack accepted a post whose acknowledgement was
// lost.
func (e *Engine) EscalateIfExpired(ctx context.Context, approvalID string) (bool, error) {
	return escalateOnce(ctx, e.pool, e.slackConn, approvalID)
}

func escalateOnce(ctx context.Context, pool *pgxpool.Pool, conn *fx.Conn, approvalID string) (bool, error) {
	var state, channel string
	var revision int64
	if err := pool.QueryRow(ctx,
		`SELECT state, subject_revision, channel_id FROM approval_requests WHERE approval_id = $1`,
		approvalID).Scan(&state, &revision, &channel); err != nil {
		return false, err
	}
	if state != "pending" {
		return false, nil
	}
	workflowID := "approval-flow:" + approvalID
	var due time.Time
	if err := pool.QueryRow(ctx,
		`SELECT due FROM miniapp_wait_expiries WHERE tenant_id = $1 AND flow_key = $2 AND signal = 'approval.decision'`,
		Tenant, workflowID).Scan(&due); err != nil {
		return false, err
	}
	if time.Now().Before(due) {
		return false, nil
	}
	var status string
	if err := pool.QueryRow(ctx,
		`SELECT status FROM durable_workflows WHERE tenant_id = $1 AND id = $2`, Tenant, workflowID).Scan(&status); err != nil {
		return false, err
	}
	if status != "failed" && status != "canceled" {
		return false, nil
	}
	// Claim: insert pending, or re-claim a pending row whose lease expired
	// (crash or failed post recovery). A posted row is never re-claimed.
	var claimed string
	err := pool.QueryRow(ctx,
		`INSERT INTO approval_escalations (approval_id, revision, state, lease_until, attempts)
VALUES ($1, $2, 'pending', now() + interval '1 minute', 1)
ON CONFLICT (approval_id, revision) DO UPDATE
SET lease_until = now() + interval '1 minute', attempts = approval_escalations.attempts + 1, updated_at = now()
WHERE approval_escalations.state = 'pending'
  AND (approval_escalations.lease_until IS NULL OR approval_escalations.lease_until < now())
RETURNING approval_id`,
		approvalID, revision).Scan(&claimed)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil // posted already, or another worker holds the lease
	}
	if err != nil {
		return false, err
	}
	post, err := slackpoc.BotPostCapability().Call(ctx, conn, slackpoc.PostReq{
		Channel: channel,
		Text:    fmt.Sprintf("Approval %s expired without a decision (revision %d) - escalating", approvalID, revision),
	}, sdk.EffectID("escalate-"+approvalID))
	if err != nil {
		// Release the lease so a durable retry can post; at the attempt limit
		// the row is dead-lettered with its error instead of retrying forever.
		if _, derr := pool.Exec(ctx,
			`UPDATE approval_escalations
SET state = CASE WHEN attempts >= $3 THEN 'dead' ELSE state END,
    lease_until = CASE WHEN attempts >= $3 THEN NULL ELSE now() - interval '1 second' END,
    last_error = $4, updated_at = now()
WHERE approval_id = $1 AND revision = $2 AND state = 'pending'`,
			approvalID, revision, MaxEscalationAttempts, err.Error()); derr != nil {
			return false, derr
		}
		return false, err
	}
	if _, err := pool.Exec(ctx,
		`UPDATE approval_escalations SET state = 'posted', posted_ts = $3, lease_until = NULL, updated_at = now()
WHERE approval_id = $1 AND revision = $2`, approvalID, revision, post.TS); err != nil {
		return false, err
	}
	return true, nil
}

// escalationArgs is one durable escalation retry.
type escalationArgs struct {
	// TenantID stamps the fenced River job (the runner refuses unstamped jobs).
	TenantID   string `json:"tenant_id"`
	ApprovalID string `json:"approval_id"`
}

func (escalationArgs) Kind() string { return "poc.escalation.retry" }

type escalationWorker struct {
	river.WorkerDefaults[escalationArgs]
	run func(ctx context.Context, approvalID string) (bool, error)
}

func (w *escalationWorker) Work(ctx context.Context, job *river.Job[escalationArgs]) error {
	_, err := w.run(ctx, job.Args.ApprovalID)
	return err // River retries on error
}

// EnqueueEscalationRetry inserts one durable escalation retry job.
func (e *Engine) EnqueueEscalationRetry(ctx context.Context, approvalID string) error {
	return enqueueEscalationRetry(ctx, e.enqueue, approvalID)
}

func enqueueEscalationRetry(ctx context.Context, client *river.Client[pgx.Tx], approvalID string) error {
	_, err := client.Insert(ctx, escalationArgs{TenantID: Tenant, ApprovalID: approvalID}, &river.InsertOpts{
		Queue:      "default",
		UniqueOpts: river.UniqueOpts{ByArgs: true},
	})
	return err
}

// RecoverPendingEscalations enqueues a durable retry for every pending
// escalation whose lease expired (crash or failed post). This is the sweeper
// entry point the R5 production service will call.
func (e *Engine) RecoverPendingEscalations(ctx context.Context) (int, error) {
	return recoverPending(ctx, e.pool, e.enqueue)
}

// policyGrants is the ingress permission set: the requester may start, and
// each configured approver may decide. No default subjects.
func policyGrants(approvers []string) []authz.Grant {
	out := []authz.Grant{
		{Subject: Requester, Object: "op:approval.start", Operation: "approval.start"},
		{Subject: Requester, Object: "op:approval.request", Operation: "start"},
	}
	for _, a := range approvers {
		out = append(out, authz.Grant{Subject: a, Object: "op:approval.decide", Operation: "approval.decide"})
	}
	return out
}
