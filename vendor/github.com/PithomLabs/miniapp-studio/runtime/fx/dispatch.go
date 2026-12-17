package fx

// Dispatch-certainty machine (G1-01, plan §13/G1-1). The DISPATCH
// dimension — was this effect handed to execution? — is distinct
// from the EXECUTION dimension (journal states). Without it, a
// dispatcher crash between "decide" and "journal" leaves redelivery
// unable to distinguish "never dispatched" (safe to dispatch) from
// "dispatched, outcome unknown" (must reconcile first). Blind
// redispatch in the second case double-executes; this machine
// forbids it structurally.
//
// States: NotDispatched (zero value; an absent row reads the same),
// Dispatching, Dispatched, Unknown. Keyed by stable identity
// (tenant, namespace, key) — never attempt/time/random/line.
// Transitions are compare-and-swap on state: concurrent dispatchers
// converge on the winner; the loser holds for redelivery.
//
// Owners per state: Dispatching → dispatcher; Dispatched → worker
// (execution owns from handoff; the record stays as evidence);
// Unknown → operator while held, reconciler while exiting. Evidence
// is durable per state (who decided, what receipt, why ambiguous).
//
// Crash semantics: a dispatcher crash leaves Dispatching behind.
// Redelivery HOLDS on Dispatching with the recorded evidence — it
// never auto-resets. Held records exit via ReconcileDispatch,
// which cross-checks the minirun journal by stable identity and
// CASes the machine's reconcile verdict (landed → Dispatched /
// replay; never-seen → NotDispatched / safe to dispatch;
// unknowable → hold). A lost handoff receipt (mark error) moves
// Dispatching → Unknown, whose exits reconcile the same way
// before any re-dispatch. No automatic caller yet: redelivery
// and operator tooling invoke the reconciler; sweeper wiring
// follows the G4 sweep disposition (F3).

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/PithomLabs/miniapp-studio/kernel/journal"
	"github.com/PithomLabs/miniapp-studio/pgutil"
)

// DispatchState is one dispatch-certainty state. The zero value is
// NotDispatched, matching an absent record row.
type DispatchState string

const (
	DispatchNotDispatched DispatchState = "not_dispatched"
	DispatchDispatching   DispatchState = "dispatching"
	DispatchDispatched    DispatchState = "dispatched"
	DispatchUnknown       DispatchState = "unknown"
)

// validDispatchState reports whether s is a known machine state
// (corrupt rows fail closed at load).
func validDispatchState(s DispatchState) bool {
	switch s {
	case DispatchNotDispatched, DispatchDispatching, DispatchDispatched, DispatchUnknown:
		return true
	}
	return false
}

// DispatchEvent is one machine input.
type DispatchEvent string

const (
	// EvDispatch: a dispatcher claims the effect for handoff.
	EvDispatch DispatchEvent = "dispatch"
	// EvHandedOff: the attempt reached the execution engine
	// (DoEffect invoked), with a handoff receipt as evidence.
	EvHandedOff DispatchEvent = "handed_off"
	// EvAmbiguous: the handoff receipt was lost (mark error);
	// the attempt may or may not have landed.
	EvAmbiguous DispatchEvent = "ambiguous"
	// EvReconciledApplied: stable-identity reconcile proved the
	// effect applied — converge, replay, never re-dispatch.
	EvReconciledApplied DispatchEvent = "reconciled_applied"
	// EvReconciledNotApplied: reconcile proved non-application
	// with a safety assertion — dispatch is safe again.
	EvReconciledNotApplied DispatchEvent = "reconciled_not_applied"
	// EvReconcileFailed: reconcile could not establish outcome —
	// hold for the operator.
	EvReconcileFailed DispatchEvent = "reconcile_failed"
	// EvPickedUp: a worker took up the dispatched effect
	// (idempotent owner mark; execution owns from here).
	EvPickedUp DispatchEvent = "picked_up"
)

// DispatchAction is the machine's instruction to the caller.
type DispatchAction string

const (
	// ActProceed: perform the handoff (fresh dispatch).
	ActProceed DispatchAction = "proceed"
	// ActReplay: the effect was already dispatched — proceed to
	// the idempotent execution path WITHOUT re-dispatching (no
	// evidence reset, no second handoff).
	ActReplay DispatchAction = "replay"
	// ActHold: park for redelivery/operator (never blind-retry).
	ActHold DispatchAction = "hold"
	// ActIllegal: the (state, event) pair is forbidden — callers
	// must hold; the machine never auto-recovers.
	ActIllegal DispatchAction = "illegal"
)

// dispatchTransition is the pure machine core: legal next actions
// per (state, event). Total function — every pair maps, illegal
// pairs explicitly. No I/O, no clock: the hermetic battery pins it.
func dispatchTransition(from DispatchState, ev DispatchEvent) (DispatchState, DispatchAction) {
	switch from {
	case DispatchNotDispatched:
		if ev == EvDispatch {
			return DispatchDispatching, ActProceed
		}
	case DispatchDispatching:
		switch ev {
		case EvHandedOff:
			return DispatchDispatched, ActProceed
		case EvAmbiguous:
			return DispatchUnknown, ActHold
		case EvReconciledApplied:
			// F1: journal cross-check proved the handoff
			// landed (crashed between DoEffect and the
			// finish-mark) — converge, replay, never
			// re-dispatch.
			return DispatchDispatched, ActReplay
		case EvReconciledNotApplied:
			// F1: journal cross-check proved the engine
			// never saw the attempt (crashed between the
			// claim and DoEffect, or journal PENDING) —
			// dispatch is safe again (journal-keyed
			// idempotence converges any race with a live
			// holder).
			return DispatchNotDispatched, ActProceed
		case EvReconcileFailed:
			// F1: journal state unknowable (ATTEMPTING /
			// UNKNOWN / unreadable) — hold in place for
			// redelivery/operator, never guess.
			return DispatchDispatching, ActHold
		}
	case DispatchDispatched:
		switch ev {
		case EvPickedUp:
			return DispatchDispatched, ActReplay
		case EvDispatch:
			// Already dispatched: blind re-dispatch is the
			// exact hazard. Redelivery replays; it never
			// re-enters the dispatch path.
			return DispatchDispatched, ActIllegal
		}
	case DispatchUnknown:
		switch ev {
		case EvReconciledApplied:
			return DispatchDispatched, ActReplay
		case EvReconciledNotApplied:
			return DispatchNotDispatched, ActProceed
		case EvReconcileFailed:
			return DispatchUnknown, ActHold
		case EvDispatch:
			// Unknown outcome: dispatch is safe ONLY after
			// a reconcile verdict (the NotApplied exit).
			return DispatchUnknown, ActIllegal
		}
	}
	return from, ActIllegal
}

// DispatchRole names the owner responsible for a state.
type DispatchRole string

const (
	// RoleDispatcher owns the claim and the handoff.
	RoleDispatcher DispatchRole = "dispatcher"
	// RoleWorker owns a dispatched effect (execution dimension).
	RoleWorker DispatchRole = "worker"
	// RoleOperator owns held-Unknown records (redrive decisions).
	RoleOperator DispatchRole = "operator"
)

// RoleForDispatch maps a state to its responsible role.
func RoleForDispatch(s DispatchState) DispatchRole {
	switch s {
	case DispatchDispatching:
		return RoleDispatcher
	case DispatchDispatched:
		return RoleWorker
	default:
		return RoleOperator
	}
}

// DispatchRecord is one durable dispatch row.
type DispatchRecord struct {
	Tenant    string
	Namespace string
	Key       string
	State     DispatchState
	Owner     string
	Evidence  string
}

// dispatchEvidence prefixes machine evidence (greppable, stable).
func dispatchEvidence(format string, args ...any) string {
	return "fx-dispatch: " + fmt.Sprintf(format, args...)
}

// LoadDispatch reads the dispatch record for a stable identity. An
// absent row reads as NotDispatched (same zero value). Corrupt
// states fail closed.
func LoadDispatch(ctx context.Context, pool *pgxpool.Pool, tenant, namespace, key string) (DispatchRecord, error) {
	rec := DispatchRecord{Tenant: tenant, Namespace: namespace, Key: key, State: DispatchNotDispatched}
	var state, owner, evidence string
	err := pgutil.InTenantTx(ctx, pool, tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT state, owner, evidence FROM miniapp_fx_dispatch
WHERE tenant_id = $1 AND namespace = $2 AND key = $3`, tenant, namespace, key).Scan(&state, &owner, &evidence)
	})
	if err != nil {
		if err == pgx.ErrNoRows {
			return rec, nil
		}
		return rec, fmt.Errorf("fx: load dispatch: %w", err)
	}
	rec.State = DispatchState(state)
	if !validDispatchState(rec.State) {
		return rec, fmt.Errorf("fx: corrupt dispatch state %q for %s/%s/%s (failing closed)", state, tenant, namespace, key)
	}
	rec.Owner, rec.Evidence = owner, evidence
	return rec, nil
}

// EnsureDispatchRow creates the NotDispatched row if absent
// (idempotent; concurrent creators converge on the conflict).
func EnsureDispatchRow(ctx context.Context, pool *pgxpool.Pool, tenant, namespace, key string) error {
	if err := pgutil.InTenantTx(ctx, pool, tenant, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO miniapp_fx_dispatch
(tenant_id, namespace, key, state) VALUES ($1, $2, $3, 'not_dispatched')
ON CONFLICT DO NOTHING`, tenant, namespace, key)
		return err
	}); err != nil {
		return fmt.Errorf("fx: ensure dispatch row: %w", err)
	}
	return nil
}

// legalDispatchCAS is the machine's (from,to) allowlist, mirroring
// dispatchTransition's legal edges (F2: illegal-by-construction,
// not by caller discipline). Unknown exits only via reconcile
// verdicts — never back to Dispatching. Self-loops cover the
// idempotent marks (PickedUp, ReconcileFailed).
//
// R-05: the Dispatching→Dispatching self-edge exists for ONE
// justified case — the ReconcileFailed hold (dispatchTransition
// maps EvReconcileFailed→(Dispatching, ActHold); every other
// Dispatching event is illegal or moves on). It is not a general
// re-claim: the CAS UPDATE stays guarded by state=Dispatching,
// so a holder who finished first makes the hold CAS lose
// (won=false, evidence untouched) exactly like any other edge.
// Event discipline (only the hold verdict may take this edge)
// rides dispatchTransition + ReconcileDispatch as sole caller,
// per the F2 split (allowlist = edges, events = caller entry).
func legalDispatchCAS(from, to DispatchState) bool {
	switch from {
	case DispatchNotDispatched:
		return to == DispatchDispatching
	case DispatchDispatching:
		return to == DispatchDispatched || to == DispatchUnknown || to == DispatchNotDispatched || to == DispatchDispatching
	case DispatchDispatched:
		return to == DispatchDispatched
	case DispatchUnknown:
		return to == DispatchDispatched || to == DispatchNotDispatched || to == DispatchUnknown
	}
	return false
}

// CasDispatch atomically moves (tenant, namespace, key) from→to,
// recording owner + evidence. It reports won=false when the row is
// in any other state (lost race — the caller holds; the machine
// never force-moves). Machine-illegal (from,to) pairs fail with an
// error (programming error, never contention). Absent rows read as
// NotDispatched: a from=NotDispatched CAS inserts-or-moves.
func CasDispatch(ctx context.Context, pool *pgxpool.Pool, tenant, namespace, key string, from, to DispatchState, owner, evidence string) (bool, error) {
	if !validDispatchState(from) || !validDispatchState(to) {
		return false, fmt.Errorf("fx: dispatch CAS with corrupt state %q→%q", from, to)
	}
	if !legalDispatchCAS(from, to) {
		return false, fmt.Errorf("fx: illegal dispatch transition %q→%q (machine-forbidden; check the event first)", from, to)
	}
	var won bool
	var err error
	err = pgutil.InTenantTx(ctx, pool, tenant, func(tx pgx.Tx) error {
		var tag pgconn.CommandTag
		if from == DispatchNotDispatched {
			// Insert-or-claim: absent row (or still NotDispatched)
			// moves to `to`; any other state leaves the row.
			tag, err = tx.Exec(ctx, `INSERT INTO miniapp_fx_dispatch
(tenant_id, namespace, key, state, owner, evidence, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, now())
ON CONFLICT (tenant_id, namespace, key) DO UPDATE SET
state = EXCLUDED.state, owner = EXCLUDED.owner,
evidence = EXCLUDED.evidence, updated_at = now()
WHERE miniapp_fx_dispatch.state = 'not_dispatched'`,
				tenant, namespace, key, string(to), owner, evidence)
			won = tag.RowsAffected() == 1
			return err
		}
		tag, err = tx.Exec(ctx, `UPDATE miniapp_fx_dispatch
SET state = $4, owner = $5, evidence = $6, updated_at = now()
WHERE tenant_id = $1 AND namespace = $2 AND key = $3 AND state = $7`,
			tenant, namespace, key, string(to), owner, evidence, string(from))
		won = err == nil && tag.RowsAffected() == 1
		return err
	})
	if err != nil {
		return false, fmt.Errorf("fx: dispatch CAS: %w", err)
	}
	return won, nil
}

// dispatchGate enforces the dispatch path on Execute entry: only a
// NotDispatched identity performs the Dispatching claim; Dispatched
// proceeds to idempotent replay without re-dispatching;
// Dispatching/Unknown hold with the recorded evidence (reconcile-
// first — never blind redispatch). Corrupt or unreadable rows fail
// closed.
func dispatchGate(ctx context.Context, pool *pgxpool.Pool, tenant, namespace, key, actor string) error {
	if err := EnsureDispatchRow(ctx, pool, tenant, namespace, key); err != nil {
		return &HeldError{Reason: "dispatch record unavailable", Evidence: err.Error()}
	}
	rec, err := LoadDispatch(ctx, pool, tenant, namespace, key)
	if err != nil {
		return &HeldError{Reason: "dispatch record unreadable", Evidence: err.Error()}
	}
	switch rec.State {
	case DispatchNotDispatched:
		won, err := CasDispatch(ctx, pool, tenant, namespace, key,
			DispatchNotDispatched, DispatchDispatching, actor,
			dispatchEvidence("claimed by %s", actor))
		if err != nil {
			return &HeldError{Reason: "dispatch claim failed", Evidence: err.Error()}
		}
		if !won {
			return &HeldError{Reason: "dispatch race lost; redrive past winner",
				Evidence: dispatchEvidence("concurrent claim won")}
		}
		return nil
	case DispatchDispatched:
		return nil // replay path; execution layer idempotence applies
	default:
		return &HeldError{
			Reason:   "dispatch not certain; reconcile first",
			Evidence: dispatchEvidence("state=%s owner=%s: %s", rec.State, rec.Owner, rec.Evidence),
		}
	}
}

// finishDispatch records the handoff outcome after the execution
// engine was invoked. Best-effort by design: marking must never
// override the execution outcome (the journal stays the execution
// source of truth). A lost mark degrades to hold-on-redelivery,
// never to blind redispatch. A mark ERROR (not CAS-false) moves
// Dispatching→Unknown — the receipt was lost, so certainty is.
func finishDispatch(ctx context.Context, pool *pgxpool.Pool, tenant, namespace, key, actor, receipt string) {
	won, err := CasDispatch(ctx, pool, tenant, namespace, key,
		DispatchDispatching, DispatchDispatched, actor,
		dispatchEvidence("handed off: %s", receipt))
	if err != nil {
		// Receipt lost: the handoff may or may not have been
		// recorded — certainty is Unknown, reconcile-first.
		_, _ = CasDispatch(ctx, pool, tenant, namespace, key,
			DispatchDispatching, DispatchUnknown, actor,
			dispatchEvidence("handoff receipt lost: %v", err))
		return
	}
	_ = won // false = already moved (redelivery replay); evidence stands
}

// ReconcileDispatch exits a held dispatch record via the minirun
// journal cross-check (F1). The journal key is the same stable
// triple (tenant, namespace, key) the dispatcher claimed, so the
// verdict is authoritative for this identity:
//
//   - Journal absent / PENDING → the engine never decided the
//     attempt: EvReconciledNotApplied (safe to dispatch again).
//     The safety assertion is recorded as CAS evidence.
//   - Journal CONFIRMED, or terminal FAILED → the handoff landed:
//     EvReconciledApplied (replay; never re-dispatch). FAILED
//     replays surface the terminal outcome (denied-FAILED still
//     restores via the Execute path); the evidence names the
//     journal state so applied-vs-terminal stays visible.
//   - Journal ATTEMPTING / UNKNOWN, or an unreadable journal →
//     EvReconcileFailed (hold in place; never guess). Crash
//     recovery deeper than journal state belongs to adapter
//     reconcile (reconcileOnce) and operator action.
//
// NotDispatched/Dispatched records are no-ops returning their
// natural action (proceed/replay) without touching the journal.
// A lost reconcile CAS (holder or redelivery moved first)
// reloads and reports the current state — the winner's truth,
// never a stale verdict.
//
// Race safety with a live holder rests on journal-keyed
// idempotence, not on the dispatch row: if the reconciler exits
// to NotDispatched while an attempt is in flight, redelivery
// re-enters DoEffect under the same journal key, which replays
// instead of forking. The dispatch row decides WHO proceeds;
// the journal decides WHAT ran.
func ReconcileDispatch(ctx context.Context, pool *pgxpool.Pool, store journal.Store, tenant, namespace, key, actor string) (DispatchState, DispatchAction, error) {
	rec, err := LoadDispatch(ctx, pool, tenant, namespace, key)
	if err != nil {
		return DispatchUnknown, ActHold, fmt.Errorf("fx: reconcile load: %w", err)
	}
	switch rec.State {
	case DispatchNotDispatched:
		return DispatchNotDispatched, ActProceed, nil
	case DispatchDispatched:
		return DispatchDispatched, ActReplay, nil
	}
	ev, evidence := reconcileVerdict(ctx, store, tenant, namespace, key)
	if ev == EvReconcileFailed && evidence == "" {
		// Unreadable journal: hold AND report the cause.
		return rec.State, ActHold, fmt.Errorf("fx: reconcile journal unreadable for %s/%s/%s", tenant, namespace, key)
	}
	to, act := dispatchTransition(rec.State, ev)
	won, err := CasDispatch(ctx, pool, tenant, namespace, key, rec.State, to, actor,
		dispatchEvidence("reconciled %s: %s", ev, evidence))
	if err != nil {
		return rec.State, ActHold, fmt.Errorf("fx: reconcile CAS: %w", err)
	}
	if !won {
		current, lerr := LoadDispatch(ctx, pool, tenant, namespace, key)
		if lerr != nil {
			return rec.State, ActHold, fmt.Errorf("fx: reconcile reload: %w", lerr)
		}
		return current.State, reconcileActionFor(current.State), nil
	}
	return to, act, nil
}

// reconcileActionFor reports the natural redelivery action for a
// settled state (used when the reconcile CAS loses to a winner).
func reconcileActionFor(s DispatchState) DispatchAction {
	switch s {
	case DispatchNotDispatched:
		return ActProceed
	case DispatchDispatched:
		return ActReplay
	default:
		return ActHold
	}
}

// reconcileVerdict maps the journal cross-check to a machine
// event + evidence. An empty evidence with EvReconcileFailed
// signals an unreadable journal (the caller reports the cause).
func reconcileVerdict(ctx context.Context, store journal.Store, tenant, namespace, key string) (DispatchEvent, string) {
	eff, err := store.Lookup(ctx, journal.Key{Tenant: tenant, Namespace: namespace, Key: key})
	if err != nil {
		if errors.Is(err, journal.ErrNoEffect) {
			return EvReconciledNotApplied, "journal absent: engine never saw the attempt (crash between claim and DoEffect)"
		}
		return EvReconcileFailed, ""
	}
	switch eff.State {
	case journal.StateConfirmed:
		return EvReconciledApplied, "journal CONFIRMED: handoff landed; replay, never re-dispatch"
	case journal.StateFailed:
		return EvReconciledApplied, "journal terminal FAILED: handoff landed; replay surfaces the outcome, never re-dispatch"
	case journal.StatePending:
		return EvReconciledNotApplied, "journal PENDING: no attempt decided; DoEffect resumes the open operation idempotently"
	default:
		return EvReconcileFailed, "journal " + eff.State + ": outcome unknowable; hold for redelivery/operator"
	}
}
