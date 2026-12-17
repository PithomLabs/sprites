package broker

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/PithomLabs/miniapp-studio/pgutil"
	"github.com/PithomLabs/miniapp-studio/receipts"
)

// MaxLeaseTTL caps execution grants at one hour: leases are short
// by construction, and Mint refuses anything longer.
const MaxLeaseTTL = time.Hour

var rxHex64 = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Lease describes a granted lease. It carries scope and lifecycle
// only — the access token is returned by Mint and never stored.
// CredentialVersion binds the lease to the issuing credential
// generation (F35-05): Consume requires a match.
type Lease struct {
	ID                string
	Tenant            string
	Provider          string
	Capability        string
	IntentHash        string
	SingleUse         bool
	IssuedAt          time.Time
	ExpiresAt         time.Time
	UsedAt            *time.Time
	CredentialVersion int64
}

// Broker mints execution-scoped access tokens. The KEK lives in
// memory only; refresh plaintext is decrypted per mint and never
// retained past the provider exchange.
type Broker struct {
	// Keyring (G2-05c): kek_id -> key material; curID selects
	// the sealing key. mu guards ring+current swaps
	// (RotateKEK) against concurrent Mint/Enroll use.
	mu    sync.RWMutex
	keys  map[string][]byte
	curID string
	db    *pgxpool.Pool
	ex    Exchanger
	emit  *receipts.Emitter
}

// currentKey returns the sealing key + its ID (fail-closed
// when no key is configured — nil-KEK brokers enroll/mint
// nothing).
func (b *Broker) currentKey() ([]byte, string, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.curID == "" {
		return nil, "", fmt.Errorf("broker: no KEK configured (fail-closed)")
	}
	k, ok := b.keys[b.curID]
	if !ok {
		return nil, "", fmt.Errorf("broker: current KEK %q missing from keyring (provisioning error)", b.curID)
	}
	return k, b.curID, nil
}

func (b *Broker) keyByID(id string) ([]byte, bool) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	k, ok := b.keys[id]
	return k, ok
}

// WithEmitter attaches lifecycle receipt emission (P11); receipts
// commit atomically with the state they describe. A nil emitter
// preserves the previous behavior (no receipts).
func (b *Broker) WithEmitter(e *receipts.Emitter) *Broker {
	b.emit = e
	return b
}

// principalCtxKey carries the authenticated acting principal
// for receipt attribution (G2-05b). Callers at trust
// boundaries (fx credential adapter) set it from tenantctx
// identity; absent means the historical owner-terminal
// default ("local-operator") for operator verbs.
type principalCtxKey struct{}

// WithPrincipal returns a context carrying the acting
// principal for receipt attribution.
func WithPrincipal(ctx context.Context, principal string) context.Context {
	return context.WithValue(ctx, principalCtxKey{}, principal)
}

func principalFrom(ctx context.Context) string {
	if v, ok := ctx.Value(principalCtxKey{}).(string); ok && v != "" {
		return v
	}
	return "local-operator"
}

func (b *Broker) receipt(ctx context.Context, tx pgx.Tx, tenant, action, outcome string, details map[string]string) error {
	if b.emit == nil {
		return nil
	}
	return b.emit.EmitTx(ctx, tx, receipts.Receipt{
		Tenant: tenant, Tool: receipts.ToolBroker, Action: action, Outcome: outcome,
		Agent: "studio-broker", AuthorityKind: receipts.AuthorityOwner, AuthorityID: principalFrom(ctx),
		Details: details,
	})
}

// emitFailure best-effort records a Mint/Consume failure
// outcome (G2-05b): failures previously left no broker-side
// record (fx journal evidence only). Class-only details —
// never token material. Emission errors never mask the
// original failure.
func (b *Broker) emitFailure(ctx context.Context, tenant, action, class string, details map[string]string) {
	if b.emit == nil {
		return
	}
	d := make(map[string]string, len(details)+1)
	for k, v := range details {
		d[k] = v
	}
	d["error_class"] = class
	_ = pgutil.InTenantTx(ctx, b.db, tenant, func(tx pgx.Tx) error {
		return b.receipt(ctx, tx, tenant, action, "error", d)
	})
}

// New wires the broker to its pool and provider exchanger. A nil KEK
// is allowed for verbs that never touch ciphertext (revoke/inspect);
// Enroll and Mint fail closed without one. A nil exchanger is
// allowed for verbs that never mint; Mint fails closed without one.
func New(kek []byte, db *pgxpool.Pool, ex Exchanger) (*Broker, error) {
	if kek != nil && len(kek) != kekBytes {
		return nil, fmt.Errorf("broker: KEK must be %d bytes", kekBytes)
	}
	if db == nil {
		return nil, fmt.Errorf("broker: pool is required")
	}
	keys := map[string][]byte{}
	var id string
	if kek != nil {
		cp := make([]byte, kekBytes)
		copy(cp, kek)
		id = KeyID(cp)
		keys[id] = cp
	}
	return &Broker{keys: keys, curID: id, db: db, ex: ex}, nil
}

// NewWithKeyRing wires a multi-KEK broker (G2-05c rotation):
// keys maps kek_id fingerprints to key material; currentID
// must name an entry (32 bytes each). Reads open by the
// row's stored kek_id (dual-read); writes seal with the
// current key. Recoverability rule: a stored kek_id absent
// from the ring fails closed at Mint (provisioning error).
func NewWithKeyRing(keys map[string][]byte, currentID string, db *pgxpool.Pool, ex Exchanger) (*Broker, error) {
	if db == nil {
		return nil, fmt.Errorf("broker: pool is required")
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf("broker: keyring is empty (fail-closed)")
	}
	cp := make(map[string][]byte, len(keys))
	for id, k := range keys {
		if len(k) != kekBytes {
			return nil, fmt.Errorf("broker: KEK %q must be %d bytes", id, kekBytes)
		}
		if KeyID(k) != id {
			return nil, fmt.Errorf("broker: KEK %q does not match its fingerprint", id)
		}
		c := make([]byte, kekBytes)
		copy(c, k)
		cp[id] = c
	}
	if _, ok := cp[currentID]; !ok {
		return nil, fmt.Errorf("broker: current KEK %q not in keyring", currentID)
	}
	return &Broker{keys: cp, curID: currentID, db: db, ex: ex}, nil
}

// RotateKEK registers newID/newKey (or reuses a ring entry),
// re-seals one credential under it via CAS on the presented
// ciphertext, and makes it current for future seals. A
// concurrent rotation/enroll wins the CAS; the loser gets
// ErrCredentialSuperseded and re-reads. Receipt emitted
// atomically with the re-seal.
func (b *Broker) RotateKEK(ctx context.Context, tenant, provider, newID string, newKey []byte) error {
	if len(newKey) != kekBytes {
		return fmt.Errorf("broker: rotation KEK must be %d bytes", kekBytes)
	}
	if KeyID(newKey) != newID {
		return fmt.Errorf("broker: rotation KEK %q does not match its fingerprint", newID)
	}
	b.mu.Lock()
	if b.keys == nil {
		b.keys = map[string][]byte{}
	}
	if _, ok := b.keys[newID]; !ok {
		c := make([]byte, kekBytes)
		copy(c, newKey)
		b.keys[newID] = c
	}
	b.mu.Unlock()
	return pgutil.InTenantTx(ctx, b.db, tenant, func(tx pgx.Tx) error {
		var ct []byte
		var kekID string
		if err := tx.QueryRow(ctx, `
SELECT refresh_ct, kek_id FROM studio.broker_credentials
WHERE tenant_id = $1 AND provider = $2 FOR UPDATE`, tenant, provider).Scan(&ct, &kekID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("broker: %s/%s: %w", tenant, provider, ErrCredentialNotFound)
			}
			return err
		}
		setCurrent := func() {
			b.mu.Lock()
			b.curID = newID
			b.mu.Unlock()
		}
		if kekID == newID {
			setCurrent()
			return b.receipt(ctx, tx, tenant, "credential.rotated", "ok", map[string]string{"provider": provider, "kek_id": newID})
		}
		oldKey, ok := b.keyByID(kekID)
		if !ok {
			return fmt.Errorf("broker: %s/%s: unknown kek_id %q (provisioning error)", tenant, provider, kekID)
		}
		plain, err := Open(oldKey, tenant, provider, ct)
		if err != nil {
			return fmt.Errorf("broker: %s/%s: stored credential failed authentication (wrong KEK or tampered row)", tenant, provider)
		}
		nct, err := Seal(newKey, tenant, provider, plain)
		clear(plain)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
UPDATE studio.broker_credentials SET refresh_ct = $3, kek_id = $4, updated_at = now()
WHERE tenant_id = $1 AND provider = $2 AND refresh_ct = $5 AND kek_id = $6`,
			tenant, provider, nct, newID, ct, kekID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrCredentialSuperseded
		}
		setCurrent()
		return b.receipt(ctx, tx, tenant, "credential.rotated", "ok", map[string]string{"provider": provider, "kek_id": newID})
	})
}

// Enroll seals a tenant/provider refresh token into storage.
// Re-enrollment overwrites, clears revocation, and bumps the
// credential generation (the operator re-consent path); leases
// bound to older generations stay retired. Lease history itself
// is untouched.
func (b *Broker) Enroll(ctx context.Context, tenant, provider string, refresh []byte) error {
	if tenant == "" || provider == "" {
		return fmt.Errorf("broker: enroll requires tenant and provider")
	}
	curKey, curID, kerr := b.currentKey()
	if kerr != nil {
		return kerr
	}
	ct, err := Seal(curKey, tenant, provider, refresh)
	if err != nil {
		return err
	}
	return pgutil.InTenantTx(ctx, b.db, tenant, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
INSERT INTO studio.broker_credentials (tenant_id, provider, refresh_ct, kek_id, updated_at, revoked_at)
VALUES ($1, $2, $3, $4, now(), NULL)
ON CONFLICT (tenant_id, provider) DO UPDATE
SET refresh_ct = EXCLUDED.refresh_ct, kek_id = EXCLUDED.kek_id,
    updated_at = now(), revoked_at = NULL,
    version = studio.broker_credentials.version + 1`,
			tenant, provider, ct, curID)
		if err != nil {
			return fmt.Errorf("broker: enroll %s/%s: %w", tenant, provider, err)
		}
		return b.receipt(ctx, tx, tenant, "credential.enrolled", "ok", map[string]string{"provider": provider})
	})
}

// Mint trades the stored refresh token for a short-lived access
// token bound to (tenant, provider, capability, intent). The lease
// row carries scope only; the access token returns in memory and is
// never persisted. Finalization re-checks the credential generation
// under a row lock AFTER the network exchange (F35-05): a revoke or
// re-enrollment that landed mid-exchange fails the mint instead of
// issuing a lease for a dead generation. A provider invalid_grant
// auto-revokes the dead credential (conditional on it being
// unchanged, F35-07) and fails the mint.
func (b *Broker) Mint(ctx context.Context, tenant, provider, capability, intentHash string, ttl time.Duration, singleUse bool) (leaseID, access string, expires time.Time, err error) {
	if tenant == "" || provider == "" || capability == "" {
		return "", "", time.Time{}, fmt.Errorf("broker: mint requires tenant, provider, and capability")
	}
	if !rxHex64.MatchString(intentHash) {
		return "", "", time.Time{}, fmt.Errorf("broker: intent must be a sha256 hex fingerprint")
	}
	if ttl <= 0 || ttl > MaxLeaseTTL {
		return "", "", time.Time{}, fmt.Errorf("broker: ttl must be within (0, %s]", MaxLeaseTTL)
	}
	if b.ex == nil {
		return "", "", time.Time{}, fmt.Errorf("broker: mint requires a provider exchanger")
	}
	cred, err := b.refreshFor(ctx, tenant, provider)
	if err != nil {
		// G2-05b: load failures (not-enrolled/revoked) also
		// leave a broker-side failure record (class only).
		class := "load_error"
		switch {
		case errors.Is(err, ErrCredentialNotFound):
			class = "not_found"
		case errors.Is(err, ErrCredentialRevoked):
			class = "revoked"
		}
		b.emitFailure(ctx, tenant, "lease.mint", class, map[string]string{
			"provider": provider, "capability": capability,
		})
		return "", "", time.Time{}, err
	}
	access, providerTTL, newRefresh, err := b.ex.Exchange(ctx, provider, string(cred.plain))
	rotated := newRefresh != "" && newRefresh != string(cred.plain)
	clear(cred.plain)
	if err != nil {
		class := "exchange_error"
		if errors.Is(err, ErrInvalidGrant) {
			class = "invalid_grant"
		}
		b.emitFailure(ctx, tenant, "lease.mint", class, map[string]string{
			"provider": provider, "capability": capability,
		})
	}
	if errors.Is(err, ErrInvalidGrant) {
		revoked, rerr := b.markRevoked(ctx, tenant, provider, cred.ct, cred.version)
		if rerr != nil {
			return "", "", time.Time{}, fmt.Errorf("broker: mint %s/%s: %v (revoke also failed: %v)", tenant, provider, err, rerr)
		}
		if !revoked {
			return "", "", time.Time{}, fmt.Errorf("broker: mint %s/%s: %w (credential changed mid-exchange; not auto-revoked)", tenant, provider, err)
		}
		return "", "", time.Time{}, fmt.Errorf("broker: mint %s/%s: %w (credential auto-revoked)", tenant, provider, err)
	}
	if err != nil {
		return "", "", time.Time{}, fmt.Errorf("broker: mint %s/%s: %w", tenant, provider, err)
	}
	if providerTTL < ttl {
		ttl = providerTTL
	}
	leaseID, err = newLeaseID()
	if err != nil {
		return "", "", time.Time{}, err
	}
	err = pgutil.InTenantTx(ctx, b.db, tenant, func(tx pgx.Tx) error {
		var version int64
		var revoked bool
		if err := tx.QueryRow(ctx, `
SELECT version, revoked_at IS NOT NULL FROM studio.broker_credentials
WHERE tenant_id = $1 AND provider = $2 FOR UPDATE`,
			tenant, provider).Scan(&version, &revoked); err != nil {
			return err
		}
		if revoked || version != cred.version {
			return ErrCredentialSuperseded
		}
		// Refresh rotation (G2-05): persist a provider-rotated
		// refresh token sealed, in this finalize transaction,
		// WITHOUT bumping the credential generation — the
		// lease inserted below binds cred.version and must
		// Consume against it. Discarding the rotation (prior
		// behavior) stranded the broker with a dead refresh
		// token and a spurious auto-revoke on next use.
		if rotated {
			curKey, curID, kerr := b.currentKey()
			if kerr != nil {
				return kerr
			}
			nb := []byte(newRefresh)
			ct, serr := Seal(curKey, tenant, provider, nb)
			clear(nb)
			if serr != nil {
				return serr
			}
			_ = curID
			// CAS on the presented ciphertext (P13-06/G2-05):
			// a concurrent Mint that already rotated wins; we
			// supersede instead of overwriting its rotation.
			tag, err := tx.Exec(ctx, `
UPDATE studio.broker_credentials SET refresh_ct = $3, kek_id = $5, updated_at = now()
WHERE tenant_id = $1 AND provider = $2 AND refresh_ct = $4`, tenant, provider, ct, cred.ct, curID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return ErrCredentialSuperseded
			}
		}
		if err := tx.QueryRow(ctx, `
INSERT INTO studio.broker_leases (id, tenant_id, provider, capability, intent_hash, single_use, expires_at, credential_version)
VALUES ($1, $2, $3, $4, $5, $6, now() + make_interval(secs => $7), $8)
RETURNING expires_at`,
			leaseID, tenant, provider, capability, intentHash, singleUse, ttl.Seconds(), cred.version).Scan(&expires); err != nil {
			return err
		}
		su := "false"
		if singleUse {
			su = "true"
		}
		return b.receipt(ctx, tx, tenant, "lease.minted", "ok", map[string]string{
			"provider": provider, "capability": capability, "lease": leaseID, "single_use": su,
		})
	})
	if err != nil {
		class := "finalize_error"
		if errors.Is(err, ErrCredentialSuperseded) {
			class = "superseded"
		}
		b.emitFailure(ctx, tenant, "lease.mint", class, map[string]string{
			"provider": provider, "capability": capability,
		})
		if errors.Is(err, ErrCredentialSuperseded) {
			return "", "", time.Time{}, fmt.Errorf("broker: mint %s/%s: %w (retry binds the current generation)", tenant, provider, err)
		}
		return "", "", time.Time{}, fmt.Errorf("broker: mint %s/%s: %w", tenant, provider, err)
	}
	return leaseID, access, expires, nil
}

// Consume validates a lease for one use: tenant, capability, and
// intent must match the grant; expiry, single-use, and credential
// generation are enforced atomically. A lease from a revoked or
// re-enrolled generation refuses with ErrLeaseSuperseded even when
// otherwise live. Failures are typed so adapters can react without
// parsing strings.
func (b *Broker) Consume(ctx context.Context, tenant, leaseID, capability, intentHash string) error {
	if tenant == "" || leaseID == "" {
		return fmt.Errorf("broker: consume requires tenant and lease id")
	}
	var consumed bool
	err := pgutil.InTenantTx(ctx, b.db, tenant, func(tx pgx.Tx) error {
		cmd, err := tx.Exec(ctx, `
UPDATE studio.broker_leases AS l
SET used_at = now()
WHERE l.tenant_id = $1 AND l.id = $2 AND l.capability = $3 AND l.intent_hash = $4
  AND l.expires_at > now() AND (NOT l.single_use OR l.used_at IS NULL)
  AND NOT EXISTS (
    SELECT 1 FROM studio.broker_credentials AS c
    WHERE c.tenant_id = l.tenant_id AND c.provider = l.provider
      AND (c.revoked_at IS NOT NULL OR c.version <> l.credential_version))`,
			tenant, leaseID, capability, intentHash)
		if err != nil {
			return err
		}
		consumed = cmd.RowsAffected() == 1
		if !consumed {
			return nil
		}
		var provider string
		if err := tx.QueryRow(ctx, `SELECT provider FROM studio.broker_leases WHERE tenant_id = $1 AND id = $2`,
			tenant, leaseID).Scan(&provider); err != nil {
			return err
		}
		return b.receipt(ctx, tx, tenant, "lease.consumed", "ok", map[string]string{
			"provider": provider, "capability": capability, "lease": leaseID,
		})
	})
	if err != nil {
		return fmt.Errorf("broker: consume lease %s: %w", leaseID, err)
	}
	if consumed {
		return nil
	}
	rerr := b.classifyRefusal(ctx, tenant, leaseID, capability, intentHash)
	b.emitFailure(ctx, tenant, "lease.consume", refusalClass(rerr), map[string]string{
		"capability": capability, "lease": leaseID,
	})
	return rerr
}

// refusalClass maps typed consume refusals to receipt classes.
func refusalClass(err error) string {
	switch {
	case errors.Is(err, ErrLeaseNotFound):
		return "not_found"
	case errors.Is(err, ErrLeaseExpired):
		return "expired"
	case errors.Is(err, ErrLeaseConsumed):
		return "consumed"
	case errors.Is(err, ErrLeaseMismatch):
		return "mismatch"
	case errors.Is(err, ErrLeaseSuperseded):
		return "superseded"
	default:
		return "refused"
	}
}

// Revoke marks a credential dead and retires its generation: future
// mints fail, outstanding leases refuse. The credential row is
// locked first so revoke serializes against Mint finalization
// (linearizable revocation, F35-05). Missing credentials are a
// typed NotFound (a typo'd provider must not silently "succeed").
func (b *Broker) Revoke(ctx context.Context, tenant, provider string) error {
	if tenant == "" || provider == "" {
		return fmt.Errorf("broker: revoke requires tenant and provider")
	}
	var found bool
	err := pgutil.InTenantTx(ctx, b.db, tenant, func(tx pgx.Tx) error {
		var revoked bool
		err := tx.QueryRow(ctx, `
SELECT revoked_at IS NOT NULL FROM studio.broker_credentials
WHERE tenant_id = $1 AND provider = $2 FOR UPDATE`,
			tenant, provider).Scan(&revoked)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			return err
		}
		found = true
		if revoked {
			return nil // idempotent: already dead
		}
		if _, err := tx.Exec(ctx, `
UPDATE studio.broker_credentials
SET revoked_at = now(), version = version + 1
WHERE tenant_id = $1 AND provider = $2`, tenant, provider); err != nil {
			return err
		}
		return b.receipt(ctx, tx, tenant, "credential.revoked", "ok", map[string]string{"provider": provider})
	})
	if err != nil {
		return fmt.Errorf("broker: revoke %s/%s: %w", tenant, provider, err)
	}
	if !found {
		return fmt.Errorf("broker: revoke %s/%s: %w", tenant, provider, ErrCredentialNotFound)
	}
	return nil
}

// CredentialState reports whether a credential is enrolled and
// whether it is revoked. Metadata only: no KEK use, no refresh
// plaintext, no ciphertext leaves the database.
func (b *Broker) CredentialState(ctx context.Context, tenant, provider string) (enrolled, revoked bool, err error) {
	if tenant == "" || provider == "" {
		return false, false, fmt.Errorf("broker: credential state requires tenant and provider")
	}
	err = pgutil.InTenantTx(ctx, b.db, tenant, func(tx pgx.Tx) error {
		qerr := tx.QueryRow(ctx, `
SELECT revoked_at IS NOT NULL FROM studio.broker_credentials
WHERE tenant_id = $1 AND provider = $2`, tenant, provider).Scan(&revoked)
		if qerr != nil {
			if errors.Is(qerr, pgx.ErrNoRows) {
				return nil
			}
			return qerr
		}
		enrolled = true
		return nil
	})
	if err != nil {
		return false, false, fmt.Errorf("broker: credential state %s/%s: %w", tenant, provider, err)
	}
	return enrolled, revoked, nil
}

// Leases lists lease metadata for a tenant (optionally one
// provider). Rows hold no token material, so listing is safe.
func (b *Broker) Leases(ctx context.Context, tenant, provider string) ([]Lease, error) {
	if tenant == "" {
		return nil, fmt.Errorf("broker: leases requires tenant")
	}
	var out []Lease
	err := pgutil.InTenantTx(ctx, b.db, tenant, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
SELECT id, tenant_id, provider, capability, intent_hash, single_use,
       issued_at, expires_at, used_at, credential_version
FROM studio.broker_leases
WHERE tenant_id = $1 AND ($2 = '' OR provider = $2)
ORDER BY issued_at DESC`, tenant, provider)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var l Lease
			if err := rows.Scan(&l.ID, &l.Tenant, &l.Provider, &l.Capability,
				&l.IntentHash, &l.SingleUse, &l.IssuedAt, &l.ExpiresAt, &l.UsedAt,
				&l.CredentialVersion); err != nil {
				return err
			}
			out = append(out, l)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("broker: leases %s: %w", tenant, err)
	}
	return out, nil
}

// credRead is one credential generation: plaintext for the exchange
// plus the ciphertext and version the finalize re-check binds to.
type credRead struct {
	plain   []byte
	ct      []byte
	kekID   string
	version int64
}

func (b *Broker) refreshFor(ctx context.Context, tenant, provider string) (credRead, error) {
	var out credRead
	var revoked bool
	err := pgutil.InTenantTx(ctx, b.db, tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
SELECT refresh_ct, kek_id, version, revoked_at IS NOT NULL
FROM studio.broker_credentials
WHERE tenant_id = $1 AND provider = $2`, tenant, provider).Scan(&out.ct, &out.kekID, &out.version, &revoked)
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return credRead{}, fmt.Errorf("broker: %s/%s: %w", tenant, provider, ErrCredentialNotFound)
		}
		return credRead{}, fmt.Errorf("broker: load %s/%s: %w", tenant, provider, err)
	}
	if revoked {
		return credRead{}, fmt.Errorf("broker: %s/%s: %w", tenant, provider, ErrCredentialRevoked)
	}
	key, ok := b.keyByID(out.kekID)
	if !ok {
		return credRead{}, fmt.Errorf("broker: %s/%s: unknown kek_id %q (provisioning error)", tenant, provider, out.kekID)
	}
	plain, err := Open(key, tenant, provider, out.ct)
	if err != nil {
		return credRead{}, fmt.Errorf("broker: %s/%s: stored credential failed authentication (wrong KEK or tampered row)", tenant, provider)
	}
	out.plain = plain
	return out, nil
}

// markRevoked auto-revokes after a provider invalid_grant, but only
// when the exact generation Mint exchanged is still current (F35-07):
// a concurrent re-enrollment must not be killed by a stale grant
// failure. Reports whether it revoked.
func (b *Broker) markRevoked(ctx context.Context, tenant, provider string, ct []byte, version int64) (bool, error) {
	var revoked bool
	err := pgutil.InTenantTx(ctx, b.db, tenant, func(tx pgx.Tx) error {
		cmd, err := tx.Exec(ctx, `
UPDATE studio.broker_credentials
SET revoked_at = now(), version = version + 1
WHERE tenant_id = $1 AND provider = $2 AND revoked_at IS NULL
  AND version = $3 AND refresh_ct = $4`, tenant, provider, version, ct)
		if err != nil {
			return err
		}
		revoked = cmd.RowsAffected() == 1
		if !revoked {
			return nil
		}
		return b.receipt(ctx, tx, tenant, "credential.auto-revoked", "invalid_grant", map[string]string{"provider": provider})
	})
	return revoked, err
}

// classifyRefusal names WHY Consume's atomic gate refused, so
// adapters get typed errors. The UPDATE already decided; this only
// reads rows to label the outcome.
func (b *Broker) classifyRefusal(ctx context.Context, tenant, leaseID, capability, intentHash string) error {
	var l Lease
	err := pgutil.InTenantTx(ctx, b.db, tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
SELECT provider, capability, intent_hash, single_use, expires_at, used_at, credential_version
FROM studio.broker_leases WHERE tenant_id = $1 AND id = $2`,
			tenant, leaseID).Scan(&l.Provider, &l.Capability, &l.IntentHash, &l.SingleUse, &l.ExpiresAt, &l.UsedAt, &l.CredentialVersion)
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("broker: consume lease %s: %w", leaseID, ErrLeaseNotFound)
		}
		return fmt.Errorf("broker: consume lease %s: %w", leaseID, err)
	}
	switch {
	case l.Capability != capability || l.IntentHash != intentHash:
		return fmt.Errorf("broker: consume lease %s: %w", leaseID, ErrLeaseMismatch)
	case time.Now().After(l.ExpiresAt):
		return fmt.Errorf("broker: consume lease %s: %w", leaseID, ErrLeaseExpired)
	case l.SingleUse && l.UsedAt != nil:
		return fmt.Errorf("broker: consume lease %s: %w", leaseID, ErrLeaseConsumed)
	}
	// Lease-side checks pass, so the gate refused on credential
	// generation: revoked or re-enrolled under this lease.
	var superseded bool
	err = pgutil.InTenantTx(ctx, b.db, tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
SELECT revoked_at IS NOT NULL OR version <> $3
FROM studio.broker_credentials WHERE tenant_id = $1 AND provider = $2`,
			tenant, l.Provider, l.CredentialVersion).Scan(&superseded)
	})
	if err == nil && superseded {
		return fmt.Errorf("broker: consume lease %s: %w", leaseID, ErrLeaseSuperseded)
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("broker: consume lease %s: %w", leaseID, err)
	}
	// Credential row gone, or lost a race with a concurrent
	// consumer: report the conservative terminal.
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("broker: consume lease %s: %w", leaseID, ErrLeaseSuperseded)
	}
	return fmt.Errorf("broker: consume lease %s: %w", leaseID, ErrLeaseConsumed)
}

func newLeaseID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("broker: lease id: %w", err)
	}
	return hex.EncodeToString(raw[:]), nil
}
