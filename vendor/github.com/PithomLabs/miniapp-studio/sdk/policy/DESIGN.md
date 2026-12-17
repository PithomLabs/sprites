# Runtime policy profile — design record (AP1-0-03)

All values PROPOSED. Owner ratification required before any phase
exits on them. The enforcement shape (fail-closed `Validate`, R12
startup refusal, no unbounded sentinels) is final per v3 §17.1.

## Value rationale

- `class_a_tx_default: 30s`. Class A is local-PG-tx-only; healthy
  handlers complete in milliseconds. 30s bounds pathological plans
  and cold-start slowness without masking a wedged transaction.
  Tighten per deployment, never loosen past max without a decision.
- `class_a_tx_max: 5m`. Deployment-override ceiling for genuinely
  heavy batch-adjacent Commands (bulk validation, large report
  renders). Anything slower belongs in B/C/D, not a longer bound.
- `class_a_statement_max: 10s` (`statement_timeout`). A single
  statement consuming a third of the tx budget is the canary for a
  missing index or cartesian join; fail it loudly, keep the tx.
- `class_a_lock_max: 5s` (`lock_timeout`). KeyedBy serialization
  plus row locks must never stack behind a stuck holder; 5s fails
  the waiter (retryable busy) instead of wedging the pool.
- `max_result_bytes: 1MiB`. Recorded Load/Tx results must be
  snapshots, not dumps (v3 §6.2: large objects by stable ID +
  later site). 1MiB fits views/digests/envelopes with headroom.
- `tombstone_retain_days: 90`. Terminal-identity floor AFTER work
  leaves pending/held/unresolved (which is never GC'd at all —
  v3 §4.4). 90 days covers quarterly audits + redrive windows;
  storage is bounded by business-key cardinality (P-5).

## P-5 tombstone design (identity/conflict state vs detail records)

Two stores, different lifetimes, one rule: identity/conflict
state MUST NOT expire while work is pending, held, redrivable,
or an effect outcome is unresolved; detailed results MAY compact
earlier under engine policy.

- `identity_keys(tenant, operation, logical_key)` → first-seen,
  canonical input fingerprint, terminal-state flag. Written in
  the SAME transaction as the business/dedup record (A: command
  tx; B/C/D: intake/creation path). Never updated except
  pending→terminal. GC: only terminal rows older than
  `tombstone_retain_days`, and only after proving no pending/
  held/unresolved reference (FK or explicit sweep check).
- `identity_results(...)` → full recorded results/receipts.
  Compactable per engine policy (default: 7 days after terminal),
  keyed 1:1 to identity rows so compaction can never orphan or
  resurrect an identity.
- Conflict path: same key + different fingerprint → reject with
  identity/input conflict (reads identity_keys only — works even
  after detail compaction). New business operation ⇒ new key;
  expiry of a RESULT row must not make an old key reusable
  (enforced: conflict check never consults results).

## P-1 policy-version derivation (authorization policy identity)

Go closures have no stable identity, so `Authorize`/`BindTo`
policy versions MUST be developer-declared: each signal/signal-
policy declaration carries an explicit `PolicyVersion string`
(non-empty, admission-checked; part of the derived contract per
§14.2). Semantic policy change ⇒ version bump ⇒ pending-signal
compat evaluation (drain/migrate/hold for B/C; pinned evaluation
for D — evaluate under the pinned version or refuse/hold if
unavailable, never silently under new semantics). The fail-closed
fallback stays: unknown/unavailable version ⇒ refuse or hold
delivery. Shapes land with the D signal work (AP1-D-03); the
rule is decided here so admission depth (AP1-X) can lint it.
