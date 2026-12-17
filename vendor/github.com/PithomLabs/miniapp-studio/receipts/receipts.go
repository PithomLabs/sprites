// Package receipts records F0 lifecycle facts into the framework
// audit ledger (miniapp/audit): the event half of P11. Studio
// operates the ledger; the framework owns its schema. Receipts
// record what HAPPENED (state changes and revocations); uniform
// refusals and validation failures are deliberately NOT emitted —
// failed probes are indistinguishable by design, and emitting them
// would create an oracle-by-volume plus replay flood.
//
// Every action declares its allowed detail keys; emission fails
// closed on any unexpected key, so a future secret-bearing field
// cannot slip into audit rows. Details carry identities only,
// never token bytes (pinned by canary test).
package receipts

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/PithomLabs/miniapp/audit"
)

// Action vocabulary. Tool is the F0 subsystem; Action names the
// lifecycle fact; Outcome is "ok" or the typed failure.
const (
	ToolBroker      = "broker"
	ToolInvite      = "invite"
	ToolCapability  = "capability"
	ToolOperator    = "operator"
	ToolWorkload    = "workload"
	ToolGrants      = "grants"
	MiniappStudio   = "studio"
	AuthorityOwner  = "owner-terminal"
	AuthoritySystem = "system"
	// AuthorityAsserted marks caller-supplied actor identity that
	// has NOT been authenticated (K2-M2). No production caller
	// exists yet; a future production adapter must provide
	// authenticated identity (binding K3 gate) before these
	// receipts may claim a stronger kind.
	AuthorityAsserted = "asserted"
)

// detailKeys allowlists detail fields per action. Anything else is
// a programming error and fails emission (fail closed).
var detailKeys = map[string][]string{
	"credential.enrolled":     {"provider"},
	"credential.revoked":      {"provider"},
	"credential.auto-revoked": {"provider"},
	"credential.rotated":      {"provider", "kek_id"},
	"lease.minted":            {"provider", "capability", "lease", "single_use"},
	"lease.consumed":          {"provider", "capability", "lease"},
	// G2-05b failure receipts (broker emitFailure): class-only
	// details, never credential material.
	"lease.mint":          {"provider", "capability", "error_class"},
	"lease.consume":       {"capability", "lease", "error_class"},
	"invitation.created":  {"binding", "invite", "invited_by"},
	"invitation.accepted": {"binding", "invite"},
	"invitation.revoked":  {"binding", "invite"},
	"invitation.resent":   {"binding", "invite", "replaces"},
	"snapshot.published":  {"tools", "connections"},
	"operator.offboarded": {"binding"},
	"workload.issued":     {"binding", "identity"},
	"workload.revoked":    {"identity"},
	"grant.requested":     {"grant"},
	"grant.activated":     {"grant"},
	"grant.revoked":       {"grant"},
	"grant.settled":       {"grant"},
	"grant.evaluated":     {"grant", "outcome"},
}

// Receipt is one attributable F0 lifecycle fact.
type Receipt struct {
	Tenant        string
	Tool          string
	Action        string
	Outcome       string
	Agent         string
	AuthorityKind string
	AuthorityID   string
	Details       map[string]string
}

// Emitter writes receipts through the framework audit service.
type Emitter struct {
	svc *audit.Service
}

// New wires an emitter to a pool. Logging is disabled (durable
// writes always happen); callers own terminal output.
func New(pool *pgxpool.Pool) *Emitter {
	return &Emitter{svc: audit.New(pool, nil)}
}

// EmitTx records one receipt inside the caller's transaction, so
// the receipt commits or rolls back with the state it describes
// (P11: no silent loss). A receipt failure fails the enclosing
// operation — callers must only emit facts whose persistence is
// mandatory.
func (e *Emitter) EmitTx(ctx context.Context, tx pgx.Tx, r Receipt) error {
	raw, err := validatedDetails(r)
	if err != nil {
		return err
	}
	return e.svc.InsertTx(ctx, tx, toEvent(r, raw))
}

// Emit records one receipt in its own transaction (verb-level
// post-commit ceremonies only, e.g. offboarding — service methods
// must prefer EmitTx). Loud failure: callers surface the error.
func (e *Emitter) Emit(ctx context.Context, r Receipt) error {
	raw, err := validatedDetails(r)
	if err != nil {
		return err
	}
	return e.svc.Record(ctx, toEvent(r, raw))
}

// validatedDetails enforces the action vocabulary and its detail
// allowlist, returning the encoded details.
func validatedDetails(r Receipt) (json.RawMessage, error) {
	allowed, ok := detailKeys[r.Action]
	if !ok {
		return nil, fmt.Errorf("receipts: unknown action %q", r.Action)
	}
	allow := map[string]bool{}
	for _, k := range allowed {
		allow[k] = true
	}
	var unknown []string
	for k := range r.Details {
		if !allow[k] {
			unknown = append(unknown, k)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return nil, fmt.Errorf("receipts: action %q forbids detail keys %v", r.Action, unknown)
	}
	raw, err := json.Marshal(r.Details)
	if err != nil {
		return nil, fmt.Errorf("receipts: encode details: %w", err)
	}
	return raw, nil
}

func toEvent(r Receipt, raw json.RawMessage) audit.Event {
	return audit.Event{
		TenantID:      r.Tenant,
		AgentID:       r.Agent,
		AuthorityKind: r.AuthorityKind,
		AuthorityID:   r.AuthorityID,
		MiniappID:     MiniappStudio,
		Tool:          r.Tool,
		Action:        r.Action,
		Outcome:       r.Outcome,
		Details:       raw,
	}
}
