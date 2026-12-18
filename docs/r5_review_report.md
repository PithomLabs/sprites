# Independent Reviewer Assessment — R5 Production Readiness

## 1. Identity and record

- **Role**: Reviewer (read-only credential, 0600). No ledger writes
  attempted; this written report is the recorded disposition.
- **Target**: `58784d74760cd5134f7483189d8faaedacc896e7`
  (`feat(R5): production ingress service …`), HEAD-verified, tree clean.
- **Independence**: full cold start (snapshot + seq 209–226), direct
  code inspection, framework-trace verification, clean-clone vendor
  check, and independent re-execution of all 12 gates. Nothing taken
  on trust; nothing modified in any repo, the ledger, or any service.

## 2. Governance reconciliation

- v7 design unchanged (`art_5c781652…`, `5de727e7…`); plan digest
  unchanged (`d9ed77fd…`); no v8 — correct per seq 210.
- Owner scope seq 209 + R5 plan approval seq 210 (5 guardrails);
  R5 plan digests seq 211 match working-tree files byte-for-byte
  (`032e4400…`, `8a5700a9…`); plan artifact `art_32e637ef…` verified.
- Lifecycle: commit seq 212 (`58784d7`, areas accurate) → 13 gate
  records seq 213–225 (all cite commit/plan/evidence consistently:
  12 passed, `live:click` not_run) → blocked seq 226 (live pending).
- Evidence `art_cc9cc682…` re-hashed (`58ffa169…fca29`): header
  accurate (commit, digests, provenance `slack-poc@732dba1`, config
  schema, refs, at-least-once statement). Per-gate output consistent
  EXCEPT the integration head is truncated (F-R5-2).

## 3. Focus-area verdicts

1. **River recovery: PASS.** Periodic sweep (60 s) + `RunOnStart`
   registered only on the service path; restart recovery DEMONSTRATED
   (`TestRestartRecoveryAfterCrash`, 0.86 s — proves the start tick,
   not the 60 s tick); exactly one post; duplicate/overlapping sweeps
   are harmless (unique retry enqueues + serialized atomic claims).
2. **Dead-letter: PASS.** `attempts` 1–8 then `dead` with `last_error`,
   demonstrated sequentially (`TestEscalationDeadLetter`: dead,
   attempts 8, 0 cards, no repost); dead/posted rows never re-claimed;
   concurrent boundary safe by the single-statement atomic claim
   (composition with the demonstrated race test); River retry after
   dead-lettering converges in exactly one wasted execution; loud
   (row + error + operator listing), never silent.
3. **Lifecycle: PASS.** SIGTERM/SIGINT → `Shutdown` (30 s bound) →
   idempotent `Close` (mutex flag, demonstrated double-close) →
   always via `defer`. Order correct: HTTP drain → River drain
   (`Stop` waits for in-flight jobs) → pool close; in-flight
   handlers keep a live pool. Hard-stop path also safe (post error →
   lease release → retryable; ambiguity within the documented window).
4. **Bootstrap: PASS.** Production `compose` runs only journaled /
   idempotent DDL (`CREATE IF NOT EXISTS`, two dead-column drops),
   upsert grants (restart-safe, verified in framework source), and
   never truncates/seeds/drops; `TestNewServiceKeepsExistingData`
   proves a pre-existing row survives `NewService`.
5. **Health/readiness: PASS by inspection** (execution folded into
   F-R5-1). `/healthz` = static process-alive 200; `/readyz` = DB
   ping with 503 on failure — the distinction is correct and
   sufficient (runner is in-process; gateway is outbound-only).
6. **Security: PASS.** Fail-closed config (every field required incl.
   ≥1 principal/approver; malformed JSON rejected) with genuine
   tests; `String()` redacts secret + DSN (tested); production grants
   derive solely from config (no test defaults; `Requester` is a
   domain role with no HTTP trigger); no secret/token/DSN material in
   source, tests (placeholders only), evidence, or ledger (gate +
   reviewer sweeps). Identity≠permission preserved (mapping alone
   grants nothing; empty principal denied at every layer).
7. **Evidence: 12/12 reproduced** (fresh runs; integration exit 0,
   153.0 s, all 16 tests incl. new dead-letter/restart/config suites);
   `sdk:vendor` byte-clean in a disposable clone at `58784d7`;
   `live:click` fail-closed pre-network, NOT RUN correct.

## 4. Findings

### F-R5-1 (Medium-Low, verification evidence): promised R5 wiring tests missing

- **W5.4 absent**: no signed-request test through the production mux.
  `CurrentRevision`, `Ping`, `/healthz`, `/readyz`, and the mux
  assembly (`cmd/slack-ingress/main.go:42-58`) have ZERO execution
  coverage (proven: single caller `main`, `cmd/` has no test files).
- **W5.9 absent**: no captured-log secret scan (only `String()`
  redaction is tested), though the implementation plan promises
  "logs scanned by a test".
- **W5.8 partial**: restart + idempotent close covered; mid-run
  cancel (signal → Shutdown drain → Close order) untested.
- **W5.1 partial**: DSN-missing config case untested.
- All code is correct on inspection — this is missing REQUIRED
  evidence (the D2 lesson: execute wiring claims). **Fix**: extract
  the mux builder into `host` (no behavior change), add the service
  signed-request test (covers CurrentRevision + wiring + readyz),
  the log-capture test, the DSN-missing case, and shutdown-order
  coverage. New commit + full 12-gate re-run (protocol).

### F-R5-2 (Low, evidence completeness): artifact truncates the integration head

- `art_cc9cc682…` omits the engine-test verdict lines (dead-letter /
  restart durations unconfirmable from the artifact). The run is
  honest (exit 0, 153.9 s total) but incomplete. **Fix**: regenerate
  with complete per-test lines (summarize verbose subtests instead of
  tailing). My reproduction supplies the missing verdicts (all PASS;
  restart 0.86 s).

## 5. Observations (not findings)

- **O1 (deployment precondition)**: R5 wires decide-only production;
  approval CREATION has no production trigger (no start route; starts
  were always test-driven). Before end-to-end acceptance the Owner
  must decide how the live approval gets created (e.g. a `RunStart`
  harness against the prod DB). Out of R5's approved scope — flagged
  for the deployment decision, not as a defect.
- **O2**: `last_error` has no `ADD COLUMN IF EXISTS` path for
  pre-existing DBs. Nil impact today (no production DB exists);
  adopt additive-migration discipline for future schema changes.
- **O3**: approvers removed from config leave inert fx-grant rows
  (harmless — the config-derived static layer denies first); consider
  revoking non-configured grants on startup.
- **O4/O5**: `TEST_DATABASE_URL` fallback and empty-string principal
  values accepted in production config — both fail closed downstream;
  consider tightening at startup validation.
- **O6**: nits for the next touch — stale comments (`host/host.go:500,
  512,575-577`), `attempts >=` → `==` precision, carried-over
  scenario comments, `river.Stop(Background)` unbounded drain (safe;
  platform SIGKILL escalates).

## 6. Regression and boundaries

- Miniapp untouched (not in the diff); no new operations,
  capabilities, signals, or gates; no framework change; no
  connector-policy change; module identity preserved; no new
  dependencies. P1/P2 suites green unmodified (except the
  behavior-identical `seedExpiredApproval` extraction). Commit scope
  is exactly R5 — no unrelated refactoring, no architecture reopened.
- At-least-once stays honest: no new unconditional exactly-once
  claims (only scenario-scoped test/plan comments, true in context).

## 7. Disposition: APPROVE WITH REMEDIATIONS

R5 delivers its approved scope without architectural expansion: the
service, config, recovery sweep, dead-letter, lifecycle, and
bootstrap are all correct as built, and all 12 reported PASS results
were independently reproduced. Approval is conditional on F-R5-1
(missing wiring-test evidence) and F-R5-2 (complete evidence
regeneration) — small, bounded, no redesign.

**Next**: implementer lands the test commit, re-runs all 12 gates,
records fresh evidence; Reviewer delta-confirms; ONLY then the Owner
decision on deployment/URL/secret/Slack-config/live-click — which
remain unauthorized. O1 (production start path) must be answered
before end-to-end acceptance can be designed.

*End of assessment. Reviewer role only; nothing was modified.*
