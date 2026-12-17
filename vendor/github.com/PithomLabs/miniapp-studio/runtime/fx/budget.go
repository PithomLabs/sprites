package fx

// Effect-time hard-budget checks (G1-04). Before EVERY provider send
// (each K7 try — a retry is new cost), the driver asks its
// BudgetChecker whether (tenant, scope) may spend. Exhaustion holds
// (never sends, never queues behind the pause); redelivery
// re-checks, so funding unpauses without intervention. A nil
// checker disables the gate (hosts without budgets — existing
// flows behave exactly as before).
//
// Layering: the interface is capability-scoped (fx's domain); the
// broker-backed implementation maps scope→budget row (broker's
// domain); the HOST injects it (execb.BindBudgets). fx never
// interprets broker grains; broker never sees capabilities.

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/PithomLabs/miniapp-studio/broker"
)

// BudgetChecker gates cost-bearing sends. Implementations must be
// cheap, read-only, and safe to call per try; a nil error spends,
// any error holds with its evidence.
type BudgetChecker interface {
	CheckBudget(ctx context.Context, tenant, scope string) error
}

// brokerBudgets is the broker-backed BudgetChecker: scope names the
// budget row directly (capability IDs today; the G2 Mint path adds
// provider rollups without changing this seam).
type brokerBudgets struct {
	pool *pgxpool.Pool
}

// BrokerBudgets builds the broker-backed checker over pool.
func BrokerBudgets(pool *pgxpool.Pool) BudgetChecker {
	return &brokerBudgets{pool: pool}
}

// CheckBudget implements BudgetChecker.
func (b *brokerBudgets) CheckBudget(ctx context.Context, tenant, scope string) error {
	return broker.CheckBudget(ctx, b.pool, tenant, scope)
}

// SpendRecorder is the optional write side of the budget gate
// (G2-02): after a metered credentialed send applies, the
// driver records spend exactly once for that send. Recorded
// below from the broker budgets rows; replay of a CONFIRMED
// journal attempt never re-enters the send path, so recording
// cannot double-count an applied operation.
type SpendRecorder interface {
	RecordSpend(ctx context.Context, tenant, scope string, amountMinor int64) error
}

// RecordSpend implements SpendRecorder.
func (b *brokerBudgets) RecordSpend(ctx context.Context, tenant, scope string, amountMinor int64) error {
	return broker.RecordSpend(ctx, b.pool, tenant, scope, amountMinor)
}
