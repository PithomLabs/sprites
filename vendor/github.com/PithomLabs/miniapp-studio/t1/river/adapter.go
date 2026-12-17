// Package river is Studio's centralized River adapter (decision1.md RT track):
// transactional enqueue, bounded workers, periodic scheduling, tenant-scoped
// K6-fenced execution, and version-pinned migrations. River owns delivery,
// scheduling, and queue retries; minirun/K5–K8 own execution safety; this
// package is the seam between them. Business logic never imports engine
// SDKs directly (policy boundary: engine-direct).
//
// G1-02 seam ruling (documented split, structurally enforced — see
// runtime/riverseam_test.go, the single enforcement point):
//   - t1/river is the SOLE executing-client constructor (NewRunner:
//     fencing middleware + attempt budget) and owns the tenant-auth'd
//     free enqueue functions, the resume/sweep workers, and the arg
//     types. No production worker wiring exists yet (test-only);
//     when it lands it MUST build clients via NewRunner.
//   - runtime/ never constructs executing clients: engine code holds
//     or receives injected clients, defines workers/args, declares
//     periodic schedules, and inserts at exactly five justified
//     sites (each anchors tenant WITHOUT prepareEnqueue —
//     intake-trust, in-tx validation chain, row check (×2),
//     operator role-auth; see the allowlist test). The sole runtime
//     construction is operator's stub-worker client (kind
//     validation; never executes).
//   - Stamp topology: FlowArgs/ResumeArgs embed TenantArgs (fenced
//     D/resumes queues cancel unstamped jobs); JobArgs/BatchArgs
//     stay unstamped on unfenced B/C clients. Pinned both ways.
//   - Sweep split (F3 disposition): TWO sweep workers, disjoint by
//     runtime. t1/river.SweepWorker (kind "durable-sweep",
//     tenant-stamped args) serves ONLY the t1/durable runtime
//     (DurableRuntime: due/stuck durable workflows). runtime/
//     execb.SweepWorker (kind "miniapp.flow.sweep", queue
//     "sweep", tenantless tick) serves ONLY the execb Miniapp-
//     flow runtime (Host.flowrt: flow wake sources). Kinds,
//     queues, arg shapes, and runtime types all differ — no live
//     collision is possible, and none is wired yet (constructors
//     and periodic builders exist; zero production registrations).
//     G4 wiring rule: each sweep registers ONLY its runtime;
//     cross-registration is forbidden. Pinned by the seam test.
package river

import (
	"context"
	"fmt"
	"time"

	"github.com/PithomLabs/miniapp-studio/kernel/idempotency"
	"github.com/PithomLabs/miniapp-studio/t1/durable"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	riverqueue "github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"
)

// Config builds a working Runner. Queues/Workers are required (insert-only
// callers build a bare river client and use the free Enqueue functions).
type Config struct {
	Queues   map[string]riverqueue.QueueConfig
	Workers  *riverqueue.Workers
	Periodic []*riverqueue.PeriodicJob
	Auth     TenantAuth
	Claims   idempotency.Store
	LeaseTTL time.Duration
	// MaxAttempts overrides the client retry budget (0 takes
	// DefaultClientMaxAttempts). Applies to every job on the client;
	// per-job InsertOpts can still tighten or loosen individually.
	MaxAttempts int
}

// DefaultClientMaxAttempts is the River retry budget: twice the durable
// default (F2). Derivation: a failing durable turn burns one River
// attempt per durable attempt (1:1, bounded by the durable budget),
// PLUS River-only burns that never reach IncrementAttempts — reconcile
// failures, claim/store/GetWorkflow infra errors, fencing-middleware
// pre-work failures, worker crashes, shutdown errors. The equal
// headroom absorbs infra bursts; anything beyond that is recovered by
// the stuck-workflow sweep (which makes the exact value non-fatal),
// never by silent stranding. The headroom inequality is pinned by
// TestBuildRiverConfig_MaxAttempts: raising the durable default
// without reviewing this constant fails the suite loudly.
const DefaultClientMaxAttempts = 2 * durable.DefaultMaxAttempts

// Runner is the lifecycle seam a separate worker process implements later
// without changing business execution contracts (decision1.md §1.1).
type Runner interface {
	Start(ctx context.Context) error
	Stop(ctx context.Context) error
	Client() *riverqueue.Client[pgx.Tx]
}

type runner struct {
	client *riverqueue.Client[pgx.Tx]
}

// NewRunner validates config, wires the fencing middleware, and builds the
// River client. It dials nothing (River connects on Start); all failures
// are configuration errors.
func NewRunner(pool *pgxpool.Pool, cfg Config) (Runner, error) {
	if pool == nil {
		return nil, fmt.Errorf("river: pool required")
	}
	if cfg.Workers == nil {
		return nil, fmt.Errorf("river: workers required")
	}
	if len(cfg.Queues) == 0 {
		return nil, fmt.Errorf("river: at least one queue required")
	}
	mw, err := NewFencingMiddleware(FencingConfig{
		Auth: cfg.Auth, Claims: cfg.Claims, LeaseTTL: cfg.LeaseTTL,
	})
	if err != nil {
		return nil, err
	}
	client, err := riverqueue.NewClient(riverpgxv5.New(pool), buildRiverConfig(cfg, mw))
	if err != nil {
		return nil, fmt.Errorf("river: client: %w", err)
	}
	return &runner{client: client}, nil
}

// buildRiverConfig is pure (unit-tested): it assembles the River client
// config with exactly our fencing middleware wired globally, plus the
// F2 attempt budget (explicit or default — never River's bare 25).
func buildRiverConfig(cfg Config, mw *FencingMiddleware) *riverqueue.Config {
	maxAttempts := cfg.MaxAttempts
	if maxAttempts == 0 {
		maxAttempts = DefaultClientMaxAttempts
	}
	return &riverqueue.Config{
		Queues:       cfg.Queues,
		Workers:      cfg.Workers,
		PeriodicJobs: cfg.Periodic,
		Middleware:   []rivertype.Middleware{mw},
		MaxAttempts:  maxAttempts,
	}
}

// Start begins fetching and working (blocks until ctx ends or Stop).
func (r *runner) Start(ctx context.Context) error { return r.client.Start(ctx) }

// Stop drains gracefully: in-flight jobs finish within ctx, fetchers stop.
func (r *runner) Stop(ctx context.Context) error { return r.client.Stop(ctx) }

// Client exposes the underlying client for admin reads (JobGet/Cancel).
// Enqueue through Enqueue/EnqueueTx (tenant-stamped), never raw Insert.
func (r *runner) Client() *riverqueue.Client[pgx.Tx] { return r.client }

// tenantSetter is implemented by *TenantArgs (pointer): enqueue stamps the
// verified tenant, overwriting any pre-set value (the parameter wins —
// pre-stamped args never launder through).
type tenantSetter interface {
	SetTenantID(string)
}

// prepareEnqueue validates tenant + ownership + args shape before any
// client touch. Nil client/tx are safe here: validation precedes use.
func prepareEnqueue(ctx context.Context, auth TenantAuth, tenant string, args riverqueue.JobArgs) error {
	if auth == nil {
		return fmt.Errorf("river: auth required")
	}
	if tenant == "" {
		return fmt.Errorf("river: tenant required")
	}
	setter, ok := args.(tenantSetter)
	if !ok {
		return fmt.Errorf("river: job args must embed *river.TenantArgs (pass a pointer)")
	}
	if err := auth.VerifyTenant(ctx, tenant); err != nil {
		return fmt.Errorf("river: tenant verify: %w", err)
	}
	setter.SetTenantID(tenant)
	return nil
}

// Enqueue stamps the verified tenant and inserts outside a transaction.
// Prefer EnqueueTx whenever the enqueue joins other writes atomically.
func Enqueue(ctx context.Context, client *riverqueue.Client[pgx.Tx], auth TenantAuth, tenant string, args riverqueue.JobArgs, opts *riverqueue.InsertOpts) (*rivertype.JobInsertResult, error) {
	if err := prepareEnqueue(ctx, auth, tenant, args); err != nil {
		return nil, err
	}
	return client.Insert(ctx, args, opts)
}

// EnqueueTx stamps the verified tenant and inserts inside the caller's
// pgx transaction: job row commits atomically with business writes.
func EnqueueTx(ctx context.Context, tx pgx.Tx, client *riverqueue.Client[pgx.Tx], auth TenantAuth, tenant string, args riverqueue.JobArgs, opts *riverqueue.InsertOpts) (*rivertype.JobInsertResult, error) {
	if err := prepareEnqueue(ctx, auth, tenant, args); err != nil {
		return nil, err
	}
	return client.InsertTx(ctx, tx, args, opts)
}
