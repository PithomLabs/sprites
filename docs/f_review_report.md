# Independent Reviewer Delta Confirmation — F-R5 Remediation

## 1. Identity and record

- **Role**: Reviewer (read-only credential). No ledger writes attempted;
  this written report is the recorded disposition.
- **Target**: `920f3414839f95f444dc8f4d65b6d598a2216f57`
  (`feat(R5.1)…`), HEAD-verified, tree clean.
- Full cold start (snapshot + seq 227–242), direct code inspection,
  framework-trace verification (execa conflict, River stop/drain),
  disposable-clone vendor check, independent re-execution of all 12
  gates with verdict-set comparison. Nothing modified anywhere.

## 2. Governance reconciliation

- v7 design + plan digest unchanged; no v8. Owner authorization seq 227
  (F-R5-1/F-R5-2 scope, boundaries, O1 discussion); commit seq 228
  (areas accurate); 13 gate records seq 229–241 (commit/plan/evidence
  consistent, 12 passed + live not_run); blocked seq 242 (live pending).
- Evidence `art_e45fd97f…` re-hashed (`0f6b0560…50899`): header accurate
  (commit, all five plan digests incl. `dca170b4…` for the remediation
  plan — recomputed match — provenance, config schema, refs,
  at-least-once statement) plus a complete 21-line verdict table and
  the full verbose log. F-R5-2 CLOSED.
- Committed `docs/r5_review_report.md` byte-identical to the prior
  independent report. `live:click` NOT RUN; no live authorization used.

## 3. Focus-area verdicts

1. **Production mux: PASS.** `TestIngressAppliesThroughEngine` now builds
   `NewService` + the REAL `engine.ServiceHandler(sc)`: signed request
   traverses production wiring (`CurrentRevision`, `RunDecide`) and
   applies once with the 3 s R-b assertion retained.
   `TestServiceHandlerSurface` executes `/healthz` 200, `/readyz` 200
   live and 503 after close, `Ping`, and the `CurrentRevision` error
   path (success path covered by the ingress test — jointly complete).
2. **Shutdown: PASS.** `shutdown()` extracted verbatim-order
   (HTTP → drain → db) and tested with fakes on the REAL function
   (`http>drain>db` asserted); `Close` idempotency demonstrated
   (double close); cancel-safe by mechanism (srv.Shutdown drain +
   river.Stop drain + deferred Close always runs; error paths all fall
   through to the deferred close; pool can never leak).
3. **Captured-log security: PASS.** `TestCapturedLogRedaction` captures
   real slog output of `LogConfig` and asserts absence of secret/DSN;
   `String()` redaction retained; gate + reviewer sweeps clean; pgx
   error paths interpolate hosts, never credentials (library behavior,
   stated as reasoning).
4. **Approval creation: PASS with two Low findings (FR-3, FR-4).**
   `-confirm` gates before any side effect; no network surface
   (no `net/http`); invokes the existing `approval.start` API v3
   command; sequential repeats converge (`TestCreateApprovalConverges`:
   same ref, 1 row, 1 approver set, no duplicate).
5. **Index integrity: PASS.** `CREATE UNIQUE INDEX IF NOT EXISTS`
   is idempotent and never destroys (fails closed/loud on dupes);
   existing-data test green; seeds fixed to unique subjects;
   concurrent creation safe by triple mechanism — SELECT pre-check +
   execa `ErrConflict` on same-key/different-input (framework-verified)
   + unique index backstop. No duplicate creatable by any interleaving.
6. **Flow-key fix: PASS.** The Ingress test's binding wait is now
   filtered by its own `flow_key` — REQUIRED by the `NewService`
   (no-truncate) switch, without which a prior test's binding would
   false-satisfy the wait. Test-only predicate; production resume
   path untouched, so legitimate resumption cannot break.
7. **Evidence: PASS.** 12/12 reproduced fresh (integration exit 0,
   155.2 s); unique verdict-name sets IDENTICAL (47 PASS = 47 PASS,
   zero FAIL/SKIP); the Owner's "48" = 47 PASS + the 1 expected
   live FAIL-as-NOT-RUN. `sdk:vendor` clean in a disposable clone at
   `920f341`; `live:click` fail-closed pre-network.

## 4. Findings

### FR-3 (Low, operator safety): repeat starts silently drop divergent approvers

- `host/approval_admin.go:37-42`: a repeat for an existing subject
  returns early WITHOUT recording the call's approvers. An operator
  re-running to add an approver is silently ignored — and with no
  update path plus subject uniqueness, approvers become unchangeable
  except via direct SQL. **Fix** (~5 lines): run the idempotent
  approver upsert before the early return (repeats merge), plus a
  test asserting the merge.

### FR-4 (Low, operator safety): `-channel` override can strand an approval

- `cmd/approval-create` accepts any `-channel`, but service ingress
  accepts only the configured channel: a typo'd channel posts a card
  that can never be decided (403s), spuriously escalates at expiry,
  and permanently burns the subject (unique index blocks recreation).
  Recovery today is direct SQL. **Fix** (~3 lines): validate the
  channel against the configured channel (or drop the flag), plus a
  test. Fail-closed consistency: creation must refuse what ingress
  will refuse.

## 5. Observations (not findings)

- **G-R5.1 (governance note)**: the O1(a) harness, unique index, and
  flow-key filter exceed the written remediation plan ("O1 not
  implemented in this increment"). The Owner ratified all three by
  scoping this review, the harness matches the plan's own recommended
  option (a), and all boundaries hold — but no ledger entry records
  the O1(a) mechanism decision. Recommend one Owner intent line to
  close the loop. Not a blocker.
- `cmd/*` CLIs have no unit tests (flag parsing, `-confirm` gate by
  inspection — conclusive 3-line gate; `-confirm` is an accident
  speed-bump, not the security boundary, which is DB/env access).
- Test-name drift vs the remediation plan (e.g. mux coverage folded
  into the rewired Ingress test rather than a new name): substance
  verified item-by-item; all plan substance present.

## 6. Regression and boundaries

- Miniapp untouched; no new operations/capabilities/signals/gates; no
  framework or contract change (MATCH reproduced, same fingerprint);
  module identity preserved; no new dependencies. P1/P2 suites green
  unmodified. Commit scope = remediation + Owner-scoped O1(a); no
  unrelated refactoring; settled architecture not reopened.
- At-least-once stays honest; no secret material anywhere scanned.

## 7. Disposition: APPROVE WITH REMEDIATIONS

F-R5-1 and F-R5-2 are genuinely closed: the mux, shutdown, log,
config, restart, dead-letter, and convergence evidence all execute
and pass, and the evidence artifact is complete and verified. The two
new findings are small operator-safety warts (FR-3, FR-4) in the new
harness — ~8 lines + tests, no redesign, no behavior change to
shipped paths.

**Next**: implementer lands the FR-3/FR-4 fix commit, re-runs all 12
gates, records fresh evidence; Reviewer delta-confirms (narrow);
Owner records the O1(a) mechanism line; ONLY then the production
deployment and live-acceptance decision — URL, secret, Slack config,
and live click remain unauthorized.

*End of assessment. Reviewer role only; nothing was modified.*
