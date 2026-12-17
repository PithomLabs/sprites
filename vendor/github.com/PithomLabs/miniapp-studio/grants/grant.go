// Package grants is the SINGLE canonical implementation of grant
// lifecycle and evaluation (K0 guardrail: no other package may
// implement authorization over capability grants — enforced by
// TestGrantEvaluationCanonical). Grants are provider-agnostic:
// subject (platform identity), object (opaque reference), operations
// (opaque names), lifecycle state, expiry. Meaning attaches in
// userland; the kernel decides allow/deny over committed rows only.
package grants

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/PithomLabs/miniapp-studio/pgutil"
	"github.com/PithomLabs/miniapp-studio/receipts"
)

// Lifecycle states. Only StateActive authorizes.
const (
	StatePending  = "pending"
	StateActive   = "active"
	StateRevoking = "revoking"
	StateRevoked  = "revoked"
)

// Subject types (closed, mirrors the DB CHECK).
const (
	SubjectOperator = "operator"
	SubjectService  = "service"
	SubjectWorkload = "workload"
)

const maxRefLen = 256

var (
	ErrDenied           = errors.New("grants: denied")
	ErrNotFound         = errors.New("grants: no such grant")
	ErrConflict         = errors.New("grants: concurrent transition")
	ErrCeremonyRequired = errors.New("grants: activation requires ceremony evidence")
	ErrExpired          = errors.New("grants: grant already expired")
	ErrUnknownSubject   = errors.New("grants: subject unknown, inactive, or foreign tenant")
	ErrUnsupported      = errors.New("grants: subject type not issuable")
)

// Denial reasons (internal detail; map to unauthenticated/denied
// uniformly at trust boundaries — never leak which check failed).
const (
	DeniedNoGrant = "no-grant"
	DeniedState   = "state"
	DeniedExpired = "expired"
	DeniedSubject = "subject"
)

// Ceremony verdicts from studio.ceremony_consume (K2-H2). A verdict
// other than ok refuses activation; each names the exact failure so
// tests and operators can distinguish forgery from replay.
const (
	CeremonyPurpose  = "grant-activate"
	CeremonyUnknown  = "unknown"
	CeremonyConsumed = "consumed"
	CeremonyTenant   = "tenant"
	CeremonyGrant    = "grant"
	CeremonyPurposeX = "purpose"
	CeremonyTampered = "tampered"
)

// CeremonyError reports a refused activation ceremony. Reason is one
// of the Ceremony* verdicts (internal detail at trust boundaries).
type CeremonyError struct {
	Reason string
}

func (e *CeremonyError) Error() string {
	return "grants: ceremony " + e.Reason
}

// ceremonyFingerprint binds (purpose, tenant, grant) into the
// tamper-evident value stored at registration and recomputed at
// activation. Actor is attribution, not binding: it is recorded in
// the ledger and audit, but the fingerprint covers only the fields
// that define WHAT may activate.
func ceremonyFingerprint(tenant, grantID string) string {
	sum := sha256.Sum256([]byte("k2-ceremony-v1|" + CeremonyPurpose + "|" + tenant + "|" + grantID))
	return hex.EncodeToString(sum[:])
}

// RegisterCeremony mints a single-use activation ceremony through
// the privileged owner-only path (studio.ceremony_register). Call
// with an OWNER pool — the application role holds no EXECUTE here
// (forgery fails by privilege, proven by negative test). purpose is
// explicit so future ceremony kinds can share the ledger; only
// CeremonyPurpose activates. approvalRef is opaque provenance (e.g.
// an approve.Record fingerprint) recorded immutably for auditors.
func RegisterCeremony(ctx context.Context, owner *pgxpool.Pool, tenant, grantID, actor, purpose, approvalRef string) (string, error) {
	if err := checkTenant(tenant); err != nil {
		return "", err
	}
	if err := checkRef("grant", grantID); err != nil {
		return "", err
	}
	if err := checkRef("actor", actor); err != nil {
		return "", err
	}
	if purpose == "" || len(purpose) > 64 {
		return "", fmt.Errorf("grants: bad purpose")
	}
	if len(approvalRef) > maxRefLen {
		return "", fmt.Errorf("grants: bad approval ref")
	}
	id, err := pgutil.RandomHex(16)
	if err != nil {
		return "", err
	}
	var got string
	if err := owner.QueryRow(ctx,
		`SELECT studio.ceremony_register($1, $2, $3, $4, $5, $6, $7)`,
		id, tenant, grantID, actor, purpose, ceremonyFingerprint(tenant, grantID), approvalRef,
	).Scan(&got); err != nil {
		// No row = the definer's shape guard refused (Go
		// pre-validation should have caught it first).
		if errors.Is(err, pgx.ErrNoRows) {
			return "", fmt.Errorf("grants: ceremony registration refused")
		}
		return "", err
	}
	return got, nil
}

// DeniedError carries the machine reason for a denial.
type DeniedError struct{ Reason string }

func (e *DeniedError) Error() string { return fmt.Sprintf("%v: %s", ErrDenied, e.Reason) }

// Grant mirrors one capability_grants row.
type Grant struct {
	Tenant     string
	ID         string
	Subject    string
	SubjectID  string
	Object     string
	Operations []string
	State      string
	// ExpiresAt is nil for grants that never expire (K2-L1: NULL
	// expiry means no expiry). A non-nil instant is compared
	// against database time; expires_at <= now() denies.
	ExpiresAt *time.Time
	Version   int64
}

// Store evaluates and transitions grants against one pool.
type Store struct {
	pool *pgxpool.Pool
	emit *receipts.Emitter
}

// New binds grant operations to pool (application role).
func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// WithEmitter attaches audit emission. Receipts commit or roll back
// with the state they describe; emission failure fails the operation.
func (s *Store) WithEmitter(e *receipts.Emitter) *Store {
	s.emit = e
	return s
}

func checkRef(field, v string) error {
	if v == "" || len(v) > maxRefLen || strings.ContainsRune(v, 0) {
		return fmt.Errorf("grants: bad %s", field)
	}
	return nil
}

// reservedNamespace is the non-tenant scope marker. Tenant IDs must be
// non-empty and never collide with it. (v0.2.0 G0: inlined from the
// removed orch.ValidTenantID; same semantics, grants-local rule.)
const reservedNamespace = "global"

func checkTenant(tenant string) error {
	if tenant == "" || tenant == reservedNamespace {
		return fmt.Errorf("grants: invalid tenant")
	}
	return nil
}

// notFoundOr maps a transition lookup failure to ErrNotFound ONLY
// when the row is genuinely absent (K2-M1). Connection loss,
// permission errors, serialization failures, and every other
// operational fault propagate with cause — a caller must never
// conclude "nothing to revoke" from a broken database.
func notFoundOr(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// Request records a pending grant. The subject must exist, be active,
// and belong to the tenant (definer oracle); service subjects are
// refused — no queryable service registry exists, so issuance would
// be unauditable (fail closed; future work, not silent trust).
// expiresAt nil means the grant never expires; otherwise expiry is
// enforced on database time at activation and every evaluation.
func (s *Store) Request(ctx context.Context, tenant, subjectType, subjectID, object string, operations []string, expiresAt *time.Time, createdBy string) (Grant, error) {
	var zero Grant
	if err := checkTenant(tenant); err != nil {
		return zero, err
	}
	switch subjectType {
	case SubjectOperator, SubjectWorkload:
	case SubjectService:
		return zero, fmt.Errorf("%w: service registry absent", ErrUnsupported)
	default:
		return zero, fmt.Errorf("grants: unknown subject type")
	}
	if err := checkRef("subject", subjectID); err != nil {
		return zero, err
	}
	if err := checkRef("object", object); err != nil {
		return zero, err
	}
	if len(operations) == 0 {
		return zero, fmt.Errorf("grants: at least one operation required")
	}
	for _, op := range operations {
		if err := checkRef("operation", op); err != nil {
			return zero, err
		}
	}
	// K2-M2: created_by is REQUIRED asserted attribution (nonempty,
	// shaped). It is recorded as kind "asserted" — never as
	// authenticated identity. A future production adapter must
	// supply authenticated identity (binding K3 gate).
	if err := checkRef("created_by", createdBy); err != nil {
		return zero, err
	}
	id, err := pgutil.RandomHex(16)
	if err != nil {
		return zero, err
	}
	var out Grant
	err = pgutil.InTenantTx(ctx, s.pool, tenant, func(tx pgx.Tx) error {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT studio.grant_subject_check($1, $2, $3)`,
			subjectType, tenant, subjectID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrUnknownSubject
		}
		if err := tx.QueryRow(ctx, `
INSERT INTO studio.capability_grants
  (tenant_id, id, subject_type, subject_id, object, operations, state, expires_at, created_by)
VALUES ($1, $2, $3, $4, $5, $6, 'pending', $7, $8)
RETURNING state, version`,
			tenant, id, subjectType, subjectID, object, operations, expiresAt, createdBy,
		).Scan(&out.State, &out.Version); err != nil {
			return err
		}
		out = Grant{Tenant: tenant, ID: id, Subject: subjectType, SubjectID: subjectID,
			Object: object, Operations: operations, State: out.State, ExpiresAt: expiresAt, Version: out.Version}
		return s.emitTx(ctx, tx, tenant, "grant.requested", "ok", map[string]string{"grant": id}, receipts.AuthorityAsserted, createdBy)
	})
	if err != nil {
		return zero, err
	}
	return out, nil
}

// Activate moves pending → active. ceremonyRef is REQUIRED and
// VERIFIED (K2-H2): it must name a registered, unconsumed ceremony
// bound to exactly this tenant and grant with purpose
// "grant-activate" (see RegisterCeremony + studio.ceremony_consume).
// Arbitrary strings are refused with *CeremonyError; an empty ref is
// refused with ErrCeremonyRequired before any SQL. The subject is
// re-verified (bindings may have lapsed since request).
// Verification, consumption, and the transition commit atomically.
// Concurrent activation loses closed.
func (s *Store) Activate(ctx context.Context, tenant, id, ceremonyRef, actor string) (Grant, error) {
	var zero Grant
	if err := checkTenant(tenant); err != nil {
		return zero, err
	}
	if err := checkRef("ceremony", ceremonyRef); err != nil {
		return zero, ErrCeremonyRequired
	}
	if err := checkRef("actor", actor); err != nil {
		return zero, err
	}
	var out Grant
	err := pgutil.InTenantTx(ctx, s.pool, tenant, func(tx pgx.Tx) error {
		var g Grant
		var expired bool
		if err := tx.QueryRow(ctx, `
SELECT subject_type, subject_id, object, operations, state, expires_at, version,
       (expires_at IS NOT NULL AND expires_at <= now())
FROM studio.capability_grants WHERE tenant_id = $1 AND id = $2 FOR UPDATE`,
			tenant, id).Scan(&g.Subject, &g.SubjectID, &g.Object, &g.Operations, &g.State, &g.ExpiresAt, &g.Version, &expired); err != nil {
			return notFoundOr(err)
		}
		if g.State != StatePending {
			return ErrConflict
		}
		// K2-L2: never activate a grant that can never authorize.
		// Expiry is judged on database time (same predicate as
		// Evaluate), never the caller's clock.
		if expired {
			return ErrExpired
		}
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT studio.grant_subject_check($1, $2, $3)`,
			g.Subject, tenant, g.SubjectID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrUnknownSubject
		}
		// K2-H2: verify-and-consume the ceremony atomically with
		// the transition. The definer locks the ceremony row,
		// checks tenant/grant/purpose/single-use, and marks
		// consumed; Go then recomputes the binding fingerprint
		// and constant-time compares. ANY failure below rolls
		// the consumption back with the activation — a ceremony
		// is never consumed for a grant that did not activate.
		var verdict string
		if err := tx.QueryRow(ctx, `SELECT studio.ceremony_consume($1, $2, $3)`,
			tenant, id, ceremonyRef).Scan(&verdict); err != nil {
			return err
		}
		stored, okVerdict := strings.CutPrefix(verdict, "ok:")
		if !okVerdict {
			return &CeremonyError{Reason: verdict}
		}
		if subtle.ConstantTimeCompare([]byte(stored), []byte(ceremonyFingerprint(tenant, id))) != 1 {
			return &CeremonyError{Reason: CeremonyTampered}
		}
		var version int64
		if err := tx.QueryRow(ctx, `
UPDATE studio.capability_grants
SET state = 'active', ceremony_ref = $1, version = version + 1, updated_at = now()
WHERE tenant_id = $2 AND id = $3 AND state = 'pending' AND version = $4
RETURNING version`,
			ceremonyRef, tenant, id, g.Version).Scan(&version); err != nil {
			return ErrConflict
		}
		out = Grant{Tenant: tenant, ID: id, Subject: g.Subject, SubjectID: g.SubjectID,
			Object: g.Object, Operations: g.Operations, State: StateActive,
			ExpiresAt: g.ExpiresAt, Version: version}
		return s.emitTx(ctx, tx, tenant, "grant.activated", "ok", map[string]string{"grant": id}, receipts.AuthorityAsserted, actor)
	})
	if err != nil {
		return zero, err
	}
	return out, nil
}

// Revoke moves active → revoking (denies at once) or pending →
// revoked (nothing to wind down). No ceremony required: revocation
// must never be blocked. revoked_at records decision time in both
// cases; Settle finalizes revoking → revoked.
func (s *Store) Revoke(ctx context.Context, tenant, id, actor string) (Grant, error) {
	var zero Grant
	if err := checkTenant(tenant); err != nil {
		return zero, err
	}
	if err := checkRef("actor", actor); err != nil {
		return zero, err
	}
	var out Grant
	err := pgutil.InTenantTx(ctx, s.pool, tenant, func(tx pgx.Tx) error {
		var g Grant
		if err := tx.QueryRow(ctx, `
SELECT subject_type, subject_id, object, operations, state, expires_at, version
FROM studio.capability_grants WHERE tenant_id = $1 AND id = $2 FOR UPDATE`,
			tenant, id).Scan(&g.Subject, &g.SubjectID, &g.Object, &g.Operations, &g.State, &g.ExpiresAt, &g.Version); err != nil {
			return notFoundOr(err)
		}
		next := StateRevoked
		if g.State == StateActive {
			next = StateRevoking
		} else if g.State != StatePending {
			return ErrConflict
		}
		var version int64
		if err := tx.QueryRow(ctx, `
UPDATE studio.capability_grants
SET state = $1, revoked_at = now(), version = version + 1, updated_at = now()
WHERE tenant_id = $2 AND id = $3 AND state = $4 AND version = $5
RETURNING version`,
			next, tenant, id, g.State, g.Version).Scan(&version); err != nil {
			return ErrConflict
		}
		// K2-L2: complete authoritative state, like Request/Activate.
		out = Grant{Tenant: tenant, ID: id, Subject: g.Subject, SubjectID: g.SubjectID,
			Object: g.Object, Operations: g.Operations, State: next,
			ExpiresAt: g.ExpiresAt, Version: version}
		return s.emitTx(ctx, tx, tenant, "grant.revoked", "ok", map[string]string{"grant": id}, receipts.AuthorityAsserted, actor)
	})
	if err != nil {
		return zero, err
	}
	return out, nil
}

// Settle moves revoking → revoked (terminal, irreversible). The
// caller confirms downstream effects cleared; the audit row records
// who settled and when. Settling an already-revoked grant is
// idempotent success (no version bump, no duplicate audit) for
// crash-recovery callers; any other non-revoking state conflicts.
func (s *Store) Settle(ctx context.Context, tenant, id, actor string) (Grant, error) {
	var zero Grant
	if err := checkTenant(tenant); err != nil {
		return zero, err
	}
	if err := checkRef("actor", actor); err != nil {
		return zero, err
	}
	var out Grant
	err := pgutil.InTenantTx(ctx, s.pool, tenant, func(tx pgx.Tx) error {
		var g Grant
		if err := tx.QueryRow(ctx, `
SELECT subject_type, subject_id, object, operations, state, expires_at, version
FROM studio.capability_grants WHERE tenant_id = $1 AND id = $2 FOR UPDATE`,
			tenant, id).Scan(&g.Subject, &g.SubjectID, &g.Object, &g.Operations, &g.State, &g.ExpiresAt, &g.Version); err != nil {
			return notFoundOr(err)
		}
		// K2-L2: settling an already-revoked grant is idempotent
		// success (crash-recovery friendly): current state back,
		// no version bump, no duplicate transition audit.
		if g.State == StateRevoked {
			out = Grant{Tenant: tenant, ID: id, Subject: g.Subject, SubjectID: g.SubjectID,
				Object: g.Object, Operations: g.Operations, State: StateRevoked,
				ExpiresAt: g.ExpiresAt, Version: g.Version}
			return nil
		}
		if g.State != StateRevoking {
			return ErrConflict
		}
		var version int64
		if err := tx.QueryRow(ctx, `
UPDATE studio.capability_grants
SET state = 'revoked', version = version + 1, updated_at = now()
WHERE tenant_id = $1 AND id = $2 AND state = 'revoking' AND version = $3
RETURNING version`,
			tenant, id, g.Version).Scan(&version); err != nil {
			return ErrConflict
		}
		out = Grant{Tenant: tenant, ID: id, Subject: g.Subject, SubjectID: g.SubjectID,
			Object: g.Object, Operations: g.Operations, State: StateRevoked,
			ExpiresAt: g.ExpiresAt, Version: version}
		return s.emitTx(ctx, tx, tenant, "grant.settled", "ok", map[string]string{"grant": id}, receipts.AuthorityAsserted, actor)
	})
	if err != nil {
		return zero, err
	}
	return out, nil
}

// Evaluate is the canonical authorization decision: allow iff an
// active, unexpired grant covers (subject, object, operation) AND
// the subject is still valid — all evaluated in the database, with
// expiry on database time (never caller clocks). With an emitter
// attached, the decision and its receipt commit atomically; without
// one this is a pure check. Denials carry machine reasons; map them
// uniformly at trust boundaries.
func (s *Store) Evaluate(ctx context.Context, tenant, subjectType, subjectID, object, operation string) error {
	if err := checkTenant(tenant); err != nil {
		return err
	}
	decide := func(tx pgx.Tx) (string, string, error) {
		var id, state string
		var expired bool
		// K2-H1: existential authorization. An authorizing row
		// (active + unexpired) wins whenever one exists — a newer
		// expired/pending/revoking row must not shadow it. When
		// nothing authorizes, the representative is deterministic:
		// expired actives (closest to authorizing) first, then
		// recency, then id. (tenant_id, id) is the PK and the
		// query fixes the tenant, so id makes the order total —
		// identical timestamps cannot flap the decision.
		err := tx.QueryRow(ctx, `
SELECT id, state, (expires_at IS NOT NULL AND expires_at <= now())
FROM studio.capability_grants
WHERE tenant_id = $1 AND subject_type = $2 AND subject_id = $3
  AND object = $4 AND $5 = ANY (operations)
ORDER BY (state = 'active' AND (expires_at IS NULL OR expires_at > now())) DESC,
         (state = 'active') DESC,
         updated_at DESC, id ASC
LIMIT 1`,
			tenant, subjectType, subjectID, object, operation).Scan(&id, &state, &expired)
		if err != nil {
			// No matching row at all (ErrNoRows) or a lookup
			// failure: both deny. Evaluate stays deny-on-error
			// by design (K2-M1 explicitly excludes this path
			// from error reclassification).
			return "", DeniedNoGrant, nil
		}
		if state != StateActive {
			return id, DeniedState, nil
		}
		if expired {
			return id, DeniedExpired, nil
		}
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT studio.grant_subject_check($1, $2, $3)`,
			subjectType, tenant, subjectID).Scan(&ok); err != nil {
			return "", "", err
		}
		if !ok {
			return id, DeniedSubject, nil
		}
		return id, "", nil
	}
	var reason string
	err := pgutil.InTenantTx(ctx, s.pool, tenant, func(tx pgx.Tx) error {
		id, r, err := decide(tx)
		if err != nil {
			return err
		}
		reason = r
		if s.emit == nil {
			return nil
		}
		outcome := "allow"
		if r != "" {
			outcome = "deny"
		}
		return s.emitTx(ctx, tx, tenant, "grant.evaluated", outcome, map[string]string{"grant": id, "outcome": outcome}, receipts.AuthoritySystem, "studio-grants")
	})
	if err != nil {
		return err
	}
	if reason != "" {
		return &DeniedError{Reason: reason}
	}
	return nil
}

func (s *Store) emitTx(ctx context.Context, tx pgx.Tx, tenant, action, outcome string, details map[string]string, kind, actor string) error {
	if s.emit == nil {
		return nil
	}
	return s.emit.EmitTx(ctx, tx, receipts.Receipt{
		Tenant: tenant, Tool: receipts.ToolGrants, Action: action, Outcome: outcome,
		Agent: "studio-grants", AuthorityKind: kind, AuthorityID: actor,
		Details: details,
	})
}
