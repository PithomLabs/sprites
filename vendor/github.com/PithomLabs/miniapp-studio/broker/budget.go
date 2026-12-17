package broker

// Hard cost budgets (G1-04): caps that pause new cost-bearing work.
// One row per (tenant, scope) in minor currency units. Absent row =
// unbounded (explicit adoption); spent >= cap = hard pause. The
// effect-time check (fx) calls CheckBudget before every provider
// send; spend RECORDING lands with the G2 Mint path (RecordSpend
// is provided + tested now as its hook). Pool-based free functions
// (no KEK: budgets are accounting, not crypto). Every op runs
// inside pgutil.InTenantTx (the inviolable tenant-context rule).

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/PithomLabs/miniapp-studio/pgutil"
)

// BudgetExhaustedError reports a hard-paused scope: spent reached
// cap. Callers hold cost-bearing work (never send, never queue
// behind the pause — redelivery re-checks).
type BudgetExhaustedError struct {
	Tenant string
	Scope  string
	Spent  int64
	Cap    int64
}

func (e *BudgetExhaustedError) Error() string {
	return fmt.Sprintf("broker: budget exhausted for %s/%s (spent %d >= cap %d)",
		e.Tenant, e.Scope, e.Spent, e.Cap)
}

// Budget is one cap row.
type Budget struct {
	CapMinor   int64
	SpentMinor int64
}

// GetBudget reads one budget row. exists=false (nil error) means no
// cap adopted — the scope is unbounded.
func GetBudget(ctx context.Context, pool *pgxpool.Pool, tenant, scope string) (Budget, bool, error) {
	var b Budget
	var exists bool
	err := pgutil.InTenantTx(ctx, pool, tenant, func(tx pgx.Tx) error {
		qerr := tx.QueryRow(ctx, `SELECT cap_minor, spent_minor FROM studio.broker_budgets
WHERE tenant_id = $1 AND scope = $2`, tenant, scope).Scan(&b.CapMinor, &b.SpentMinor)
		if qerr != nil {
			if qerr == pgx.ErrNoRows {
				return nil
			}
			return fmt.Errorf("broker: get budget: %w", qerr)
		}
		exists = true
		return nil
	})
	if err != nil {
		return Budget{}, false, err
	}
	return b, exists, nil
}

// SetBudget adopts or replaces the cap for one scope (spend kept).
// Negative caps refuse (a cap is a bound, never a debt).
func SetBudget(ctx context.Context, pool *pgxpool.Pool, tenant, scope string, capMinor int64) error {
	if scope == "" {
		return fmt.Errorf("broker: budget scope required")
	}
	if capMinor < 0 {
		return fmt.Errorf("broker: negative budget cap refused")
	}
	return pgutil.InTenantTx(ctx, pool, tenant, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO studio.broker_budgets
(tenant_id, scope, cap_minor, spent_minor, updated_at)
VALUES ($1, $2, $3, 0, now())
ON CONFLICT (tenant_id, scope) DO UPDATE SET
cap_minor = EXCLUDED.cap_minor, updated_at = now()`,
			tenant, scope, capMinor); err != nil {
			return fmt.Errorf("broker: set budget: %w", err)
		}
		return nil
	})
}

// RecordSpend adds minor units to one scope's spend. Scopes with no
// row stay rowless (unbounded scopes track nothing — no surprise
// rows). Negative amounts refuse. Atomic single-row update; the
// G2 Mint path calls this as spend commits.
func RecordSpend(ctx context.Context, pool *pgxpool.Pool, tenant, scope string, amountMinor int64) error {
	if amountMinor < 0 {
		return fmt.Errorf("broker: negative spend refused")
	}
	if amountMinor == 0 {
		return nil
	}
	return pgutil.InTenantTx(ctx, pool, tenant, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE studio.broker_budgets
SET spent_minor = spent_minor + $3, updated_at = now()
WHERE tenant_id = $1 AND scope = $2`, tenant, scope, amountMinor)
		if err != nil {
			return fmt.Errorf("broker: record spend: %w", err)
		}
		_ = tag // zero rows = unbounded scope: nothing to track
		return nil
	})
}

// CheckBudget enforces the hard pause: unbounded scopes pass; a
// present cap with spent >= cap fails with *BudgetExhaustedError
// (errors.As). Every cost-bearing send path checks before sending.
func CheckBudget(ctx context.Context, pool *pgxpool.Pool, tenant, scope string) error {
	b, exists, err := GetBudget(ctx, pool, tenant, scope)
	if err != nil {
		return err
	}
	if !exists {
		return nil
	}
	if b.SpentMinor >= b.CapMinor {
		return &BudgetExhaustedError{Tenant: tenant, Scope: scope, Spent: b.SpentMinor, Cap: b.CapMinor}
	}
	return nil
}

// IsBudgetExhausted reports hard-pause refusals.
func IsBudgetExhausted(err error) bool {
	var be *BudgetExhaustedError
	return errors.As(err, &be)
}
