package sdk

// Call-site identity rules, v1 (G1-03/G1-4). The authoritative record
// for how EffectIDs stay stable across retries, redrives, deploys,
// and refactors. EffectID = H(tenant, operation, logicalKey,
// recordID?, site): every component must be STABLE or the identity
// splits (one effect, two IDs → double execution) or collides (two
// intents, one ID → first-wins convergence, see rule 7).
//
// Rule 1 — explicit stable sites. Every Effect/Load/Tx/Wait/Sleep
// verb names its site via Site("...") (fixed) or SiteFor(prefix,
// key) (occurrences). Site names and SiteFor prefixes MUST be
// string literals in Miniapp source (admit rule
// identity/site-literal; `// admit:allow` escapes with reason).
// Flow handlers additionally require literal sites end-to-end
// (flowtranslate straight-line subset, pinned).
//
// Rule 2 — loops and fan-out. Occurrence keys MUST derive from
// immutable input/record identity (record IDs, stable indexes
// into immutable lists). NEVER time, randomness, execution IDs,
// generations, map order, mutable state, or attempt counts. The
// constructors cannot verify provenance (they receive strings);
// stability is a CALLER contract, enforced by review + the
// runtime's fail-closed record checks.
//
// Rule 3 — canonical occurrence framing. SiteFor encodes
// prefix + "\x1f" + key. The bytes are FROZEN (v0.1.3-compat,
// pinned by test): changing the framing re-keys every recorded
// EffectID. The engine-side duplicate (ids.SiteFor, decimal
// framing) was removed in G1-03 — dead code with zero callers
// and a divergent encoding is an identity-split trap. There is
// exactly one occurrence-site constructor: this one.
//
// Rule 4 — refactor semantics. Renaming a site, prefix, or
// operation creates a NEW identity (old journal rows stop
// matching; in-flight effects redrive under the new ID as fresh
// work). Treat renames as migrations: drain or dual-record
// before renaming identity components.
//
// Rule 5 — version semantics. Version routes async compatibility;
// it does NOT scope EffectIDs. The same key under a new Version
// replays the RECORDED response (first-wins). When new code
// changes what an effect MEANS, the app must version-scope its
// keys (new operation name or key component), or the old
// response replays into new logic. Deploy skew across Resp
// shapes holds via F-04 envelopes (never reinterpret).
//
// Rule 6 — re-execution semantics. The same key redelivered is
// the SAME effect: replay, never re-execute. Flow replay order
// is enforced by ReplayCursor (definition order; divergence
// wedges, never recovers into executing). B/C redelivery replays
// through the journal + the G1-01 dispatch record (Dispatched
// replays without re-dispatching; uncertain states hold for
// reconcile-first).
//
// Rule 7 — collision handling. Two intents sharing one EffectID
// CONVERGE on the first recorded decision (dedupe wins; the
// second intent's input is NOT executed). Intake refuses
// same-key-different-fingerprint (ErrConflict — explicit
// disambiguation required). fx replays the recorded response
// for same-key redelivery regardless of the new request bytes
// (pinned by test: one provider send, first response wins).
// LogicalKey derivation (app-supplied) MUST therefore separate
// distinct intents — collapsing two intents into one key is
// silent work-dropping, caught only by review.

// IdentityRulesVersion pins this record (rules evolve by versioned
// amendment with compat analysis, never silent edits).
const IdentityRulesVersion = 1
