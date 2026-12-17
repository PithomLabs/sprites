package host

// Production composition: migrations and non-destructive DDL only. It never
// truncates, seeds fixtures or drops data.

import (
	"context"
)

// NewService composes the PRODUCTION ingress runtime from a validated
// configuration. It shares all execution wiring with the tested runtime but
// performs no destructive bootstrap.
func NewService(ctx context.Context, sc ServiceConfig) (*Engine, error) {
	return compose(ctx, sc.DSN, sc.BotGatewayURL, composeOptions{
		truncate:       false,
		fxApprovers:    sc.Approvers,
		staticSubjects: sc.Approvers,
		sweep:          true,
	})
}

// CurrentRevision reads the current subject revision of one approval.
func (e *Engine) CurrentRevision(ctx context.Context, approvalID string) (int64, error) {
	var rev int64
	err := e.pool.QueryRow(ctx, `SELECT subject_revision FROM approval_requests WHERE approval_id = $1`, approvalID).Scan(&rev)
	return rev, err
}

// Ping checks the database connection (readiness).
func (e *Engine) Ping(ctx context.Context) error {
	return e.pool.Ping(ctx)
}
