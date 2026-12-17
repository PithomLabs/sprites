package grants

// Tenant envelope queries for the v2.2 framework (plan2 V2P1-03
// capability gate, V2P1-05 state). These live in grants/ because
// TestGrantEvaluationCanonical forbids ANY production file
// outside grants/ from touching capability_grants — the K0
// single-implementation guardrail. Semantics intentionally
// mirror Evaluate's allow rule (active + unexpired on
// database time + oracle-valid subject); the difference is
// shape, not authority: envelope coverage asks "does any
// currently-valid subject in this tenant hold this
// capability" instead of deciding for one caller. Callers
// run these inside their own transactions (no TOCTOU).

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// TenantCapabilityCovered reports whether an active, unexpired
// grant row for (object, operation) exists in the tenant with
// a currently oracle-valid subject. Expiry uses database
// time, like Evaluate.
func TenantCapabilityCovered(ctx context.Context, tx pgx.Tx, tenant, object, operation string) (bool, error) {
	if err := checkTenant(tenant); err != nil {
		return false, err
	}
	if object == "" || operation == "" {
		return false, fmt.Errorf("grants: object and operation required")
	}
	var covered bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(
		SELECT 1 FROM studio.capability_grants
		WHERE tenant_id = $1 AND object = $2 AND $3 = ANY (operations)
		  AND state = 'active'
		  AND (expires_at IS NULL OR expires_at > now())
		  AND studio.grant_subject_check(subject_type, $1, subject_id))`,
		tenant, object, operation).Scan(&covered); err != nil {
		return false, err
	}
	return covered, nil
}

// Capability is one tenant-held (object, operations) grant,
// for envelope display (never a decision by itself).
type Capability struct {
	Object     string
	Operations []string
}

// ListTenantCapabilities returns the tenant's currently
// authorizing grants (same allow rule as coverage), ordered
// by object. Display only: admission re-checks coverage at
// decision time.
func ListTenantCapabilities(ctx context.Context, tx pgx.Tx, tenant string) ([]Capability, error) {
	if err := checkTenant(tenant); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT object, operations FROM studio.capability_grants
		WHERE tenant_id = $1 AND state = 'active'
		AND (expires_at IS NULL OR expires_at > now())
		AND studio.grant_subject_check(subject_type, $1, subject_id)
		ORDER BY object`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Capability{}
	for rows.Next() {
		var c Capability
		if err := rows.Scan(&c.Object, &c.Operations); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
