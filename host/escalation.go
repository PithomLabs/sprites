package host

// Durable escalation operations: bounded retries, dead-letter and recovery
// sweep. Delivery is at-least-once; a duplicate is possible only after an
// ambiguous provider acknowledgement.

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
)

// MaxEscalationAttempts bounds escalation retries before dead-lettering.
const MaxEscalationAttempts = 8

// Escalation is one durable escalation record.
type Escalation struct {
	ApprovalID string
	Revision   int64
	State      string
	Attempts   int
	PostedTS   string
	LastError  string
}

// Escalations lists escalation records for the operator.
func (e *Engine) Escalations(ctx context.Context) ([]Escalation, error) {
	rows, err := e.pool.Query(ctx,
		`SELECT approval_id, revision, state, attempts, posted_ts, last_error FROM approval_escalations ORDER BY approval_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Escalation
	for rows.Next() {
		var es Escalation
		if err := rows.Scan(&es.ApprovalID, &es.Revision, &es.State, &es.Attempts, &es.PostedTS, &es.LastError); err != nil {
			return nil, err
		}
		out = append(out, es)
	}
	return out, rows.Err()
}

// sweepArgs is the periodic recovery tick (tenant-stamped for the fenced runner).
type sweepArgs struct {
	TenantID string `json:"tenant_id"`
}

func (sweepArgs) Kind() string { return "poc.escalation.sweep" }

type sweepWorker struct {
	river.WorkerDefaults[sweepArgs]
	run func(ctx context.Context) (int, error)
}

func (w *sweepWorker) Work(ctx context.Context, job *river.Job[sweepArgs]) error {
	_, err := w.run(ctx)
	return err
}

// periodicJobs registers the recovery sweep when the service is composed.
func periodicJobs(sweep bool) []*river.PeriodicJob {
	if !sweep {
		return nil
	}
	return []*river.PeriodicJob{
		river.NewPeriodicJob(river.PeriodicInterval(time.Minute),
			func() (river.JobArgs, *river.InsertOpts) {
				return sweepArgs{TenantID: Tenant}, &river.InsertOpts{Queue: "default"}
			}, &river.PeriodicJobOpts{RunOnStart: true}),
	}
}

// recoverPending enqueues a durable retry for every pending escalation whose
// lease expired (crash or failed post).
func recoverPending(ctx context.Context, pool *pgxpool.Pool, client *river.Client[pgx.Tx]) (int, error) {
	rows, err := pool.Query(ctx,
		`SELECT approval_id FROM approval_escalations WHERE state = 'pending' AND (lease_until IS NULL OR lease_until < now())`)
	if err != nil {
		return 0, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, id := range ids {
		if err := enqueueEscalationRetry(ctx, client, id); err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}
