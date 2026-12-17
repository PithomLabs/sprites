package fx

// G2-02 credentialed dispatch seam (amended design §§B–D,
// plans/prompt82/g2-02-design.md). The Role 2b Effect boundary
// obtains broker-managed credentials per provider send:
//
//   - Binding derivation is fx-internal, from the bound Call
//     (capability := Cap.Ref().ID canonical, operation :=
//     Decl.Name, tenant/principal := tenantctx/Perm) plus the
//     host-registered CredentialBinding (provider/target
//     labels recorded at bind time). Request payloads never
//     supply a security dimension.
//   - Mint+Consume happen inside oneProviderTry, once per
//     send, after AuthorizeAttempt + budget (commit wiring
//     in fx.go). Consume proves authorization-to-send only —
//     never journal evidence of provider contact.
//   - Fail-closed credential-required semantics: when a
//     minter is configured (host opted into credentialed
//     mode), every capability must carry an explicit binding
//     — Credentialed or explicitly Uncredentialed. Omission
//     denies before send. With no minter configured the
//     legacy unauthenticated path remains the documented
//     compatibility contract for not-yet-migrated hosts.
//   - Raw tokens never leave this package: MintedLease.token
//     is unexported, set only by the fx-internal adapter,
//     consumed only by the Conn injection carrier (conn.go).
//     No exported API returns token material.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/PithomLabs/miniapp-studio/broker"
	"github.com/PithomLabs/miniapp-studio/connector"
	"github.com/PithomLabs/miniapp-studio/grants"
	"github.com/PithomLabs/miniapp-studio/runtime/internal/tenantctx"
)

// BindingKind classifies a capability's credential requirement.
// The classification is explicit host registration data (2b
// binary wiring), never request data.
type BindingKind string

const (
	// BindingCredentialed: sends require grant evaluation,
	// Mint, and Consume before provider contact.
	BindingCredentialed BindingKind = "credentialed"
	// BindingUncredentialed: host explicitly attests this
	// capability's provider needs no credential (the only
	// legitimate bypass of the mint path in credentialed mode).
	BindingUncredentialed BindingKind = "uncredentialed"
)

// DefaultMintTTL bounds a minted lease when binding.TTL is 0.
const DefaultMintTTL = 5 * time.Minute

// CredentialBinding is the host-registered, per-capability
// credential contract (approved engine-side binding, P12-O1:
// recorded at BindCapability-equivalent wiring time; never
// derived from origins, payloads, or runtime strings).
type CredentialBinding struct {
	Kind BindingKind
	// Provider is the broker provider identity (required for
	// credentialed bindings). It is a label resolved by the
	// host's broker enrollment, recorded at bind time.
	Provider string
	// Target optionally names the authorized target identity;
	// empty means origin-bound (target identity := Provider).
	Target string
	// ConnectionID is an opaque audit identifier (the spec
	// connection ID); never a secret, never authorization.
	ConnectionID string
	// HeaderName/Scheme select the injected auth header
	// (defaults: "Authorization" / "Bearer").
	HeaderName string
	Scheme     string
	// TTL bounds the lease (0 = DefaultMintTTL; broker caps
	// at its MaxLeaseTTL regardless).
	TTL time.Duration
	// GrantObject/GrantOperation override the defaults used
	// for grants.Evaluate (CapabilityID / Decl.Name) when a
	// capability's grant vocabulary differs (G2-03 mapping).
	// Empty = default. Explicit override keeps distinct
	// object/operation grant rows usable without collapsing
	// the two dimensions into one string.
	GrantObject    string
	GrantOperation string
	// Metered marks spend-tracked credentialed sends:
	// Metered=true requires SpendMinor > 0 (validated at bind
	// time); Metered=false is the EXPLICIT unmetered
	// classification — zero is never an accidental default
	// for a metered capability.
	Metered    bool
	SpendMinor int64
}

// isHTTPToken reports whether s is a valid RFC 7230 token
// (header field name / auth scheme shapes): tchars only.
func isHTTPToken(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range []byte(s) {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case strings.IndexByte("!#$%&'*+-.^_`|~", c) >= 0:
		default:
			return false
		}
	}
	return true
}

func (b CredentialBinding) validate(capID string) error {
	switch b.Kind {
	case BindingCredentialed:
		if strings.TrimSpace(b.Provider) == "" {
			return fmt.Errorf("fx: credential binding for %q requires Provider (fail-closed)", capID)
		}
		// P13-05: injection header name/scheme validated at
		// bind time (RFC 7230 token chars; no CRLF/colon/space)
		// so a malformed binding fails fast here instead of
		// surfacing as a send-time transport failure.
		if b.HeaderName != "" && !isHTTPToken(b.HeaderName) {
			return fmt.Errorf("fx: credential binding for %q has invalid HeaderName %q (bind-time validation, P13-05)", capID, b.HeaderName)
		}
		if b.Scheme != "" && !isHTTPToken(b.Scheme) {
			return fmt.Errorf("fx: credential binding for %q has invalid Scheme %q (bind-time validation, P13-05)", capID, b.Scheme)
		}
		if b.TTL < 0 || b.TTL > broker.MaxLeaseTTL {
			return fmt.Errorf("fx: credential binding for %q TTL %v outside (0, %v] (fail-closed at bind)", capID, b.TTL, broker.MaxLeaseTTL)
		}
		if b.Metered && b.SpendMinor <= 0 {
			return fmt.Errorf("fx: metered credential binding for %q requires SpendMinor > 0 (fail-closed: zero is unmetered-only when Metered=false)", capID)
		}
		if !b.Metered && b.SpendMinor != 0 {
			return fmt.Errorf("fx: unmetered credential binding for %q must not carry SpendMinor", capID)
		}
		return nil
	case BindingUncredentialed:
		if b.Provider != "" || b.Metered || b.SpendMinor != 0 {
			return fmt.Errorf("fx: uncredentialed binding for %q must not carry Provider/metering", capID)
		}
		return nil
	default:
		return fmt.Errorf("fx: credential binding for %q has unknown kind %q (want credentialed|uncredentialed)", capID, b.Kind)
	}
}

// MintRequest is assembled inside fx (oneProviderTry) from the
// bound Call. Tenant/principal are deliberately absent: they
// are read from tenantctx/Perm by the adapter, never carried
// as settable fields.
type MintRequest struct {
	EffectID       string // call.Key (ids.EffectID)
	Seq            int    // per-try attempt sequence (nextAttemptSeq)
	IntentHash     string // mintIntentHash output (fx-computed)
	Provider       string // binding.Provider
	CapabilityID   string // call.Cap.Ref().ID (canonical)
	Operation      string // call.Decl.Name
	Target         string // binding.Target, or Provider when origin-bound
	ConnectionID   string // binding.ConnectionID (audit identifier only)
	SubjectID      string // trusted identity: Perm.Subject else Actor (fx-filled)
	GrantObject    string // binding override or CapabilityID (fx-filled)
	GrantOperation string // binding override or Decl.Name (fx-filled)
	TTL            time.Duration
}

// MintedLease is the recordable result of a Mint. The access
// token field is unexported: only the fx-internal adapter can
// set it, and only the Conn injection carrier reads it.
type MintedLease struct {
	LeaseID   string
	ExpiresAt time.Time
	// CredentialVersion is informational only: broker.Mint
	// does not return the credential generation; enforcement
	// happens server-side at Consume. Zero = not reported.
	CredentialVersion int64
	token             string
}

func (l MintedLease) hasToken() bool { return l.token != "" }

// CredentialMinter mints (and consumes) per-send credentials
// for the Role 2b Effect boundary. Implementations must be
// safe for concurrent use (Execute sends may race across
// Effects; per-Effect serialization is the dispatch gate's).
type CredentialMinter interface {
	MintForEffect(ctx context.Context, req MintRequest) (MintedLease, error)
	ConsumeLease(ctx context.Context, req MintRequest, lease MintedLease) error
}

// BusinessRequest carries the fully-derived invocation
// identity for host business authorization (G2-08). Every
// field is fx-derived from the bound Call + trusted context —
// never request payload.
type BusinessRequest struct {
	Tenant       string
	Principal    string // installed actor (tenantctx)
	SubjectID    string // grants subject (Perm.Subject else Actor)
	CapabilityID string // call.Cap.Ref().ID (canonical)
	Operation    string // call.Decl.Name
	Target       string // effective binding target
	EffectID     string // call.Key
}

// BusinessAuthorizer is the host business-authorization seam
// (G2-08): application-owned rules (e.g. account standing,
// feature entitlements) evaluated inside the credentialed
// send, after the descriptor gate and before Mint. Nil =
// no-op (hosts without business rules keep prior behavior).
// A denial is terminal for this Effect (tryTerminal,
// noSendMarker) — business refusals are decisions, not
// transients. Implementations must not embed secrets in
// returned errors (evidence persists outcome text).
type BusinessAuthorizer interface {
	AuthorizeBusiness(ctx context.Context, req BusinessRequest) error
}

// GrantEvaluator is the fx-local seam over grants.Store
// (satisfied directly by *grants.Store).
type GrantEvaluator interface {
	Evaluate(ctx context.Context, tenant, subjectType, subjectID, object, operation string) error
}

// brokerMinter is the canonical CredentialMinter: grants
// evaluation (subject-type resolved by the grants oracle,
// see resolveGrant) followed by broker Mint/Consume.
type brokerMinter struct {
	broker *broker.Broker
	grants GrantEvaluator
}

// NewBrokerMinter builds the canonical minter. Nil inputs
// yield nil (host then runs uncredentialed-legacy mode only
// if it never binds credentialed capabilities; a credentialed
// binding without a minter is refused at BindCredentials).
func NewBrokerMinter(b *broker.Broker, g GrantEvaluator) CredentialMinter {
	if b == nil || g == nil {
		return nil
	}
	return &brokerMinter{broker: b, grants: g}
}

// MintForEffect evaluates the canonical grant, then mints a
// single-use lease. Grant revocation semantics: evaluation
// runs immediately before Mint inside this call, minimizing
// the check-to-send window to this try; a revocation landing
// after evaluation but before Consume/send completes this
// try (documented in-flight residual, design §E.10/§F) and
// binds from the next try/redelivery. Credential revocation
// is enforced server-side at Consume via credential version.
func (m *brokerMinter) MintForEffect(ctx context.Context, req MintRequest) (MintedLease, error) {
	tenant, ok := tenantctx.Resolve(ctx)
	if !ok {
		return MintedLease{}, fmt.Errorf("fx: mint requires installed tenantctx identity (fail-closed): %w", errMintDenied)
	}
	if req.SubjectID == "" {
		return MintedLease{}, fmt.Errorf("fx: mint requires trusted subject identity (fail-closed): %w", errMintDenied)
	}
	if err := m.resolveGrant(ctx, tenant, req); err != nil {
		return MintedLease{}, err
	}
	ttl := req.TTL
	if ttl == 0 {
		ttl = DefaultMintTTL
	}
	// Attribution (G2-05b): broker receipts carry the trusted
	// subject as AuthorityID (fx-filled from Perm/Actor).
	ctx = broker.WithPrincipal(ctx, req.SubjectID)
	leaseID, access, expires, err := m.broker.Mint(ctx, tenant, req.Provider, req.CapabilityID, req.IntentHash, ttl, true)
	if err != nil {
		return MintedLease{}, fmt.Errorf("fx: mint: %w", err)
	}
	if access == "" {
		return MintedLease{}, fmt.Errorf("fx: broker returned empty access token (fail-closed): %w", errMintDenied)
	}
	return MintedLease{LeaseID: leaseID, ExpiresAt: expires, token: access}, nil
}

// ConsumeLease re-evaluates the canonical grant (G2-05
// tightening: revocation between Mint and Consume now binds
// at Consume instead of only at Mint), then consumes the
// single-use lease. The residual window after Consume
// (revoke landing between Consume and provider send inside
// one try) completes this try — documented in-flight
// residual (design §E.10), bounded by lease TTL.
func (m *brokerMinter) ConsumeLease(ctx context.Context, req MintRequest, lease MintedLease) error {
	tenant, ok := tenantctx.Resolve(ctx)
	if !ok {
		return fmt.Errorf("fx: consume requires installed tenantctx identity (fail-closed): %w", errMintDenied)
	}
	if err := m.resolveGrant(ctx, tenant, req); err != nil {
		return err
	}
	ctx = broker.WithPrincipal(ctx, req.SubjectID)
	if err := m.broker.Consume(ctx, tenant, lease.LeaseID, req.CapabilityID, req.IntentHash); err != nil {
		return fmt.Errorf("fx: consume: %w", err)
	}
	return nil
}

// resolveGrant evaluates the canonical capability grant. The
// subject TYPE is not host-classified (owner constraint): the
// trusted subject ID (Perm.Subject / Actor, fx-filled) is
// resolved against the grants registries by the oracle —
// workload first (job principals), then operator — falling
// back only on a subject denial. Any other denial (no-grant,
// expired, revoked state) is terminal for this try. A subject
// in neither registry (including unsupported kinds such as
// service identities, whose oracle branch denies by
// construction) fails closed.
func (m *brokerMinter) resolveGrant(ctx context.Context, tenant string, req MintRequest) error {
	var lastErr error
	for _, subjectType := range []string{grants.SubjectWorkload, grants.SubjectOperator} {
		err := m.grants.Evaluate(ctx, tenant, subjectType, req.SubjectID, req.GrantObject, req.GrantOperation)
		if err == nil {
			return nil
		}
		lastErr = err
		var de *grants.DeniedError
		if errors.As(err, &de) && de.Reason == grants.DeniedSubject {
			continue // subject not in this registry; try next trusted registry
		}
		return fmt.Errorf("fx: grant denied: %w: %w", errMintDenied, err)
	}
	return fmt.Errorf("fx: grant denied (subject unresolved in workload/operator registries): %w: %w", errMintDenied, lastErr)
}

// errMintDenied marks definitive authorization refusals
// (grant denial, missing trusted identity, minter contract
// violation): terminal for this Effect, never retried blind.
var errMintDenied = errors.New("fx: mint denied")

// mintAndConsume runs the per-send credential sequence inside
// oneProviderTry (after AuthorizeAttempt + budget, before
// Cap.Call): bind intent -> Mint -> Consume -> injection
// carrier. Failure classification (owner invariant):
//
//   - grant/identity denial, missing token, metered-without-
//     recorder: terminal (tryTerminal, noSendMarker — zero
//     provider contact, proven);
//   - definitive broker failure (typed errors; no lease was
//     finalized): tryRetryable under the retry policy — the
//     next try re-Mints with the SAME (EffectID, seq) intent
//     because seq is journal-depth-derived and constant
//     across in-loop tries; evidence carries noSendMarker;
//   - ambiguous failure (transport/context loss during Mint,
//     or any Consume failure): tryUnknown HOLD — never blind
//     re-Mint; recovery only via reconcile verdict exit.
//
// Evidence strings here carry outcome classes and lease IDs
// (recordable metadata) — never token material.
func (d *Driver) mintAndConsume[Req, Resp any](ctx context.Context, call Call[Req, Resp], seq int, capID string, b CredentialBinding) (context.Context, tryOutcome, string, bool) {
	if b.Metered {
		if _, ok := d.Budgets.(SpendRecorder); !ok {
			return ctx, tryTerminal, fmt.Sprintf("denied: metered capability %q has no spend recorder (fail-closed); %s", capID, noSendMarker), false
		}
	}
	subjectID := call.Perm.Subject
	if subjectID == "" {
		subjectID = call.Actor
	}
	target := b.Target
	if target == "" {
		target = b.Provider // origin-bound identity
	}
	// G2-03 descriptor gate: before grant evaluation or Mint.
	if outcome, evidence, ok := d.checkDescriptor(capID, target); !ok {
		return ctx, outcome, evidence, false
	}
	// G2-03 registry cross-check (only when a Registry is
	// bound): the binding's connection must resolve and its
	// registered provider must equal the binding provider —
	// a spec connection ID can never silently redirect
	// credentials to a different provider. Missing ID under
	// a bound registry fails closed.
	if d.Connections != nil {
		if b.ConnectionID == "" {
			return ctx, tryTerminal, fmt.Sprintf("denied: credentialed binding for %q carries no ConnectionID (registry bound, fail-closed); %s", capID, noSendMarker), false
		}
		connRec, rerr := d.Connections.Resolve(ctx, b.ConnectionID)
		if rerr != nil {
			return ctx, tryTerminal, fmt.Sprintf("denied: connection %q unresolvable: %v; %s", b.ConnectionID, rerr, noSendMarker), false
		}
		if connRec.Provider != b.Provider {
			return ctx, tryTerminal, fmt.Sprintf("denied: connection %q provider %q != binding provider %q (fail-closed); %s", b.ConnectionID, connRec.Provider, b.Provider, noSendMarker), false
		}
	}
	// G2-08 business authorization: after descriptor gate,
	// before any Mint. Denial is terminal (a business refusal
	// is a decision, never a retryable transient).
	if d.Business != nil {
		breq := BusinessRequest{
			Tenant: call.Tenant, Principal: call.Actor, SubjectID: subjectID,
			CapabilityID: capID, Operation: call.Decl.Name, Target: target,
			EffectID: call.Key,
		}
		if err := d.Business.AuthorizeBusiness(ctx, breq); err != nil {
			return ctx, tryTerminal, fmt.Sprintf("denied: business authorization refused capability %q: %v; %s", capID, err, noSendMarker), false
		}
	}
	grantObject := b.GrantObject
	if grantObject == "" {
		grantObject = capID
	}
	grantOperation := b.GrantOperation
	if grantOperation == "" {
		grantOperation = call.Decl.Name
	}
	intent := mintIntentHash(call.Key, seq, call.Tenant, call.Actor, b.Provider, capID, target, 0)
	req := MintRequest{
		EffectID: call.Key, Seq: seq, IntentHash: intent,
		Provider: b.Provider, CapabilityID: capID, Operation: call.Decl.Name,
		Target: target, ConnectionID: b.ConnectionID, SubjectID: subjectID,
		GrantObject: grantObject, GrantOperation: grantOperation, TTL: b.TTL,
	}
	lease, err := d.Minter.MintForEffect(ctx, req)
	if err != nil {
		outcome, evidence, _ := classifyMintError(err)
		return ctx, outcome, evidence, false
	}
	if !lease.hasToken() {
		return ctx, tryTerminal, fmt.Sprintf("denied: minter returned no token for capability %q (fail-closed); %s", capID, noSendMarker), false
	}
	if err := d.Minter.ConsumeLease(ctx, req, lease); err != nil {
		return ctx, tryUnknown, fmt.Sprintf("consume failed for lease %s (held; send unconfirmed; no re-mint)", lease.LeaseID), false
	}
	headerName := b.HeaderName
	if headerName == "" {
		headerName = "Authorization"
	}
	scheme := b.Scheme
	if scheme == "" {
		scheme = "Bearer"
	}
	return withCredentialHeader(ctx, headerName, scheme+" "+lease.token), 0, "", true
}

// classifyMintError maps a Mint failure to its try outcome.
// Definitive = broker finalized NO lease (typed errors) or a
// local authorization refusal: safe to retry (retryable) or
// terminal (denied) respectively, both with noSendMarker.
// Ambiguous = the broker/provider exchange may have happened
// (transport loss): hold as unknown, no marker, no blind
// re-Mint — recovery is the reconcile verdict (same intent
// only ever re-presented after a NotApplied exit).
func classifyMintError(err error) (tryOutcome, string, bool) {
	switch {
	case errors.Is(err, errMintDenied):
		return tryTerminal, fmt.Sprintf("denied: %v; %s", err, noSendMarker), false
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return tryUnknown, "mint ambiguous (transport lost; held — no blind re-mint)", false
	case errors.Is(err, broker.ErrCredentialSuperseded):
		return tryRetryable, fmt.Sprintf("mint superseded (definitive, no lease); %s", noSendMarker), false
	case errors.Is(err, broker.ErrCredentialNotFound):
		// P13-02: unenrolled is terminal config state (fix =
		// enrollment), not a retryable transient — retrying
		// only burns K7 attempts with identical evidence.
		return tryTerminal, fmt.Sprintf("mint denied: no credential enrolled (terminal until enrollment); %s", noSendMarker), false
	case errors.Is(err, broker.ErrCredentialRevoked):
		// P13-02: revoked is definitive-per-credential
		// (terminal until re-enroll), not retryable.
		return tryTerminal, fmt.Sprintf("mint denied: credential revoked (terminal until re-enroll); %s", noSendMarker), false
	case errors.Is(err, broker.ErrInvalidGrant):
		return tryRetryable, fmt.Sprintf("mint definitive failure: provider rejected refresh; %s", noSendMarker), false
	default:
		return tryUnknown, "mint ambiguous (unclassified failure; held — no blind re-mint)", false
	}
}

// mintIntentHash binds a lease to exactly one send: framed
// SHA-256 over the domain separator and every authorization
// dimension of this try (design §C.3 as amended). Seq is the
// per-try attempt sequence from nextAttemptSeq — constant
// across in-loop retries of one journal attempt, advancing
// only via journal growth (decided attempts), which is what
// makes per-send intent unique under dispatchGate/K6
// serialization (P12-M1).
func mintIntentHash(effectID string, seq int, tenant, principal, provider, capabilityID, target string, grantVersion int64) string {
	h := sha256.New()
	h.Write([]byte("miniapp.mint.v1"))
	for _, part := range []string{effectID, fmt.Sprint(seq), tenant, principal, provider, capabilityID, target, fmt.Sprint(grantVersion)} {
		fmt.Fprintf(h, "\x00%d:%s", len(part), part)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// BindCredentials registers the host's credential bindings and
// (optionally) the minter on the driver. Validation is
// fail-fast: malformed bindings, or a credentialed binding
// without a minter, refuse registration. Re-binding an ID
// replaces its entry (host wiring is constructor-time only;
// concurrent Execute reads after bind are safe).
func (d *Driver) BindCredentials(minter CredentialMinter, bindings map[string]CredentialBinding) error {
	if d == nil {
		return fmt.Errorf("fx: BindCredentials on nil driver")
	}
	cp := make(map[string]CredentialBinding, len(bindings))
	for capID, b := range bindings {
		if capID == "" {
			return fmt.Errorf("fx: credential binding with empty capability ID")
		}
		if err := b.validate(capID); err != nil {
			return err
		}
		if b.Kind == BindingCredentialed && minter == nil {
			return fmt.Errorf("fx: credentialed binding for %q requires a CredentialMinter (fail-closed)", capID)
		}
		cp[capID] = b
	}
	d.Minter = minter
	d.credBindings = cp
	return nil
}

// BindDescriptors registers per-capability connector
// descriptors for the G2-03 runtime gate (replace semantics:
// the passed map becomes the registry). Each descriptor is
// Validate()d and must key-match its ID (fail-fast at bind
// time). Registration is host wiring data — not a runtime
// catalog: no lookup beyond the bound capability's own entry,
// no discovery. Descriptor consultation at mint is the
// grant→Connector runtime check (G2-03); the full Capability
// authorization boundary (trusted workload attestation,
// forged-identity and business-authorization denials) stays
// G2-08-owned.
func (d *Driver) BindDescriptors(descriptors map[string]connector.Descriptor) error {
	if d == nil {
		return fmt.Errorf("fx: BindDescriptors on nil driver")
	}
	cp := make(map[string]connector.Descriptor, len(descriptors))
	for id, desc := range descriptors {
		if id == "" || desc.ID != id {
			return fmt.Errorf("fx: descriptor key %q does not match descriptor ID %q (fail-fast)", id, desc.ID)
		}
		if err := desc.Validate(); err != nil {
			return fmt.Errorf("fx: descriptor for %q invalid: %w", id, err)
		}
		cp[id] = desc
	}
	d.descriptors = cp
	return nil
}

func (d *Driver) descriptorFor(capabilityID string) (connector.Descriptor, bool) {
	if d == nil || d.descriptors == nil {
		return connector.Descriptor{}, false
	}
	desc, ok := d.descriptors[capabilityID]
	return desc, ok
}

// checkDescriptor is the G2-03 runtime gate, evaluated inside
// mintAndConsume before grant evaluation: a credentialed send
// requires a registered descriptor whose ID is the canonical
// capability ID, whose Roles admit the Role 2b Effect boundary
// (Role 2a / UI-Edge subjects never mint — the type-split
// consequence encoded now; full role attestation is G2-08),
// and whose Targets (when non-empty) contain the effective
// binding target. Absence fails closed.
func (d *Driver) checkDescriptor(capID, target string) (tryOutcome, string, bool) {
	desc, ok := d.descriptorFor(capID)
	if !ok {
		return tryTerminal, fmt.Sprintf("denied: no connector descriptor for credentialed capability %q (fail-closed G2-03); %s", capID, noSendMarker), false
	}
	roleOK := false
	for _, r := range desc.Roles {
		if r == connector.CapRole2b {
			roleOK = true
			break
		}
	}
	if !roleOK {
		return tryTerminal, fmt.Sprintf("denied: descriptor for %q does not admit role-2b at the credentialed Effect boundary (fail-closed); %s", capID, noSendMarker), false
	}
	if len(desc.Targets) > 0 {
		found := false
		for _, t := range desc.Targets {
			if t == target {
				found = true
				break
			}
		}
		if !found {
			return tryTerminal, fmt.Sprintf("denied: target %q not in descriptor Targets for %q (fail-closed); %s", target, capID, noSendMarker), false
		}
	}
	return 0, "", true
}

// credentialBinding looks up the registered binding for a
// capability by its canonical Ref ID.
func (d *Driver) credentialBinding(capabilityID string) (CredentialBinding, bool) {
	if d == nil || d.credBindings == nil {
		return CredentialBinding{}, false
	}
	b, ok := d.credBindings[capabilityID]
	return b, ok
}
