# Scoped Adversarial Delta Review — P2 Remediation Commit

## 1. Reviewer identity and Sidekick review record

- **Role**: Reviewer (Sidekick read-only role), same reviewer credential as
  the prior cycle (`sidekick/.cache/credentials/reviewer`, 0600).
  Token never read or printed; implementer credential never used.
- **Ledger writes attempted**: none. This written report to the Owner is
  the recorded disposition (no review event vocabulary exists).
- **Independence**: all verdicts come from direct inspection of the
  target tree, the sibling repo, the ledger, and the artifacts, plus
  independent gate re-execution. Meeting `implementer` claims were
  treated as unproven until corroborated; two were disproven (D1, D2).
- **Constraints honoured**: strictly read-only. No file in any repo was
  created, modified, or deleted; mutating verification ran in
  disposable `/tmp` clones; no secret handled; no live Slack action; no
  deployment or configuration change. Target tree left exactly as found
  (HEAD `681b5da`, sole untracked file the prompt itself).

## 2. Exact target commit and worktree state

- **Target**: `681b5da33dcd0fbde23e0bebbcdfde5d60726741`
  (`fix: durable at-least-once escalation … (R1-R4,R6,R-b/c/d)`,
  2026-12-17 22:58:10 +0800). `git rev-parse HEAD` matches exactly.
- **Dependency**: `slack-poc@732dba1a70f4519a176b9161429d49745114475d`
  (HEAD of the sibling repo, tree clean).
- **Worktree**: tracked tree clean; `docs/prompt2.md` untracked (review
  input). Previous cycle's docs are now committed history.
- **Commit scope** (11 files): `host/host.go`, `host/ingress.go`,
  `host/ingress_test.go`, `host/engine_test.go`, `miniapp/flow.go` +
  its root-vendor copy, `README.md`, `docs/p2_remediation.md`,
  `docs/p2_report.md`, `docs/p2_review_report.md`, `docs/prompt.md`.
  No `go.mod`/`go.sum`/`miniapp.json`/script/framework changes. The
  committed `docs/p2_review_report.md` is byte-identical to the prior
  independent report (verified with `diff`).

## 3. Previous review disposition and findings

Prior disposition: **APPROVE WITH REMEDIATIONS** on `21072d2`, with
F1 (vendor provenance), F2 (escalation loss on post failure), F3
(event id), F4 (refusal test gaps), F5 (no service main — deferred to
R5 pre-live), F6 (README), G1 (rename acknowledgement), and
recommendations R-a–R-f. Owner verdict (seq 175) agreed, required
R1–R4+R6 in one bounded commit, promoted R-b/R-c/R-d, deferred R5.

## 4. Governing design, plan, and evidence digests

- v7 design unchanged: `art_5c7816528e8cee97edebb509`,
  `5de727e7…d92d7ac90b` (snapshot-confirmed; no new proposal).
- v7 plan digest unchanged: `d9ed77fd…38e0a2`; all 13 new gate
  records cite it with identical command/environment strings.
- New evidence: `art_668744b3fd746a98dc66d236`, re-hashed
  `b0831d5c…360b7a` — matches every new gate record and the prompt.
  Header correctly carries the new commit, both plan digests
  (P1 `77c21ee2…`, P2 `1287a707…`), the `slack-poc@732dba1`
  provenance line, skill manifest `16c80e9f…`, unchanged reference
  pins, and an explicit at-least-once statement (line 17).
- Lifecycle: Owner verdict seq 175 (`ent_53495b55…`) →
  `implementation.commit.recorded` seq 176 (`ent_12aa60a6…`,
  `681b5da`) → progress seq 177 (`ent_4d51ce2d…`, R1 provenance
  note) → 13 gate records seq 178–190 → `implementation.blocked`
  seq 191 (`ent_9665f60f…`, live pending R5 + Owner auth).
- **G1 CLOSED**: seq 175 §2.1 explicitly acknowledges the rename to
  `github.com/PithomLabs/sprites` in an Owner-authored entry. Verified.

## 5. R1–R4 and R6 findings (PASS/FAIL with references)

### R1 — Dependency provenance: PASS

- `slack-poc@732dba1` committed in the correct repo, tree clean,
  containing exactly the 3 files / 80 lines (Blocks `postBody` wiring,
  skill lessons L9–L13, manifest update).
- Block Kit support is in the COMMITTED bytes (verified in a fresh
  clone), not a dirty tree. Skill manifest at the commit hashes to
  `16c80e9f…`, matching the evidence header.
- No pre-existing independent review record for `732dba1` was found
  (ledger, both repos, and artifacts searched). Cure: this delta
  review constitutes that independent review — the 80-line diff was
  adversarially inspected (additive, backward-compatible: empty Blocks
  marshal byte-identically; no auth/transport/policy change; docs
  contain no secrets). Dependency verdict: **APPROVE, no defects**.
- Clean-checkout reproducibility PROVEN (§8).

### R2 — Durable escalation delivery: PASS

- Lease-guarded at-least-once state machine (`host/host.go:427-560`):
  atomic single-statement claim (`INSERT…ON CONFLICT DO UPDATE…
  WHERE pending AND lease-expired…RETURNING`), post, `posted` record
  on success, lease release on failure. Posted is terminal (no
  statement ever writes `pending` to an existing row).
- Failure-path, concurrency, and crash-recovery evidence is genuine
  (`host/engine_test.go:325-415`, see §7): failing-double retry,
  2-goroutine race posting exactly once, and expired-lease recovery
  driven through the REAL River worker to `posted`.
- Duplicate window honestly documented in code comment, README,
  evidence header, and seq 191. Guarantee is at-least-once per Owner
  direction (seq 175); no code/test/evidence claims unconditional
  exactly-once (one stale doc line remains: D1, §11).
- Residual design-artifact wording (v7 AC14 "exactly one…") is a known,
  Owner-accepted variance: the artifact is immutable, and seq 175 +
  prompt2 establish at-least-once as the approved reading. Flagged
  here so it is not silent.

### R3 — Interaction identity: PASS

- `host/ingress.go:160`: `slack:user:approval:action_ts`; comment and
  test (`host/ingress_test.go:125`) updated. Identical deliveries →
  identical ids; distinct approvals/users → distinct ids; stable across
  Slack retries; consumed by the `(approval_id, event_id)` dedupe.
  No delimiter ambiguity in practice (Slack ids, generated approval
  ids, and numeric timestamps contain no `:`) and no normalization.

### R4 — Refusal and authorization matrix: PARTIAL (handler PASS, allowlist FAIL → D2)

- Handler matrix genuine, all 8 new subtests reach their branches with
  exact-status assertions: wrong team 403, disallowed channel 403,
  malformed payload 400, unsupported action 400, non-POST 405,
  oversized 413 (rejected pre-auth, correct order), empty-TeamID 500
  fail-closed (`host/ingress_test.go:152-208`). Unknown-user and
  bad-signature cases retained.
- The allowlist-negative engine case (`host/engine_test.go:125-130`,
  principal `approver2`) is VACUOUS: `approver2` holds only the execa
  static grant (`host/host.go:244`) and no fx grant, so framework
  `deliverTx` rejects it at the permission check
  (`runtime/execb/deliver.go:56-72`) BEFORE `checkPolicy` invokes
  `AuthorizeDecision` (`deliver.go:170-190`). `CheckTx` is exact-match
  (`runtime/fx/grantstore.go:187-195`, no wildcards). The test passes
  via the wrong layer; the per-approval allowlist negative path REMAINS
  UNPROVEN. Fix (test-only): INSERT the fx grant for `approver2` in
  test setup and assert the error indicates the allowlist. See D2 §11.

### R6 — Documentation accuracy: PASS (substance)

- Digest typo fixed (`README.md:8`), inbound described as implemented
  with R5/URL/secret/click pending (`README.md:22-27`), NOT RUN and
  at-least-once rows accurate (`README.md:77-78`), no live or
  deployment claims. Nits (not findings): title still says "P1",
  header cites v6 only, no explicit "Mocked (loopback transport)" row.

## 6. R-b, R-c, R-d assessment

- **R-b PASS** (demonstrated): `host/engine_test.go:302-311` times the
  signed `ServeHTTP` over the real engine (verify + revision SELECT +
  Decide tx + `DeliverEvent`) and asserts the 3 s budget; `WaitState`
  runs AFTER the measurement, so async Flow work is excluded. Real PG,
  real elapsed time, no mocks.
- **R-c PASS (proof-backed, see note)**: `miniapp/flow.go:53,90`
  `parts[len(parts)-1]` cannot panic (`strings.Split` never returns an
  empty slice); `AND $2 <> ''` (`flow.go:58,95`) makes any unmapped
  decision a zero-row no-op — invalid data provably cannot change
  state (`newState` in 3 valid values or `""`). Contract fingerprint
  unchanged (MATCH reproduced), sites unchanged. NOTE: no
  execution-level negative test exists — the path is unreachable
  without bypassing the delivery authorizer that rejects malformed
  values upstream (`TestDecisionWire` covers the validator). A test
  here would be theater; the properties above are established by
  proof, stated as such.
- **R-d PASS**: empty `TeamID` refuses every request at handler top
  (`host/ingress.go:99-104`, before auth/method checks) with a genuine
  test (`empty_team_configuration_fails_closed`); the R5
  startup-validation requirement is durably recorded
  (`docs/p2_remediation.md:37`).

## 7. R2 adversarial scenario results

| # | Scenario | Verdict | Basis |
|---|---|---|---|
| 1 | First post fails, retry succeeds | PASS | Failing double surfaces error, lease released, re-claim posts |
| 2 | Crash after lease, before post | PASS | Backdated lease recovered via real River worker; 60 s bound |
| 3 | Crash after accept, before posted | PASS* | Duplicate possible, documented as the at-least-once window |
| 4 | Lease expires mid-execution | PASS* | Infeasible (60 s lease vs 10 s timeout); stall harms nothing structural |
| 5 | Concurrent claims | PASS | 2-goroutine race posts exactly once; atomic PG claim |
| 6 | Stale worker update | PASS* | No token: `posted_ts` churn only, no resurrection possible |
| 7 | 429 and transient errors | PASS | 500 demonstrated retryable; 429 same path; loud via errors/attempts |
| 8 | Retry worker crash | PASS | Same recovery as #2; lease (not job) is the mechanism |
| 9 | Pending survives restarts | PASS | PG-persisted row, no in-memory state |
| 10 | Recovery without manual action | PASS† | River path automatic and demonstrated; sweeper schedule is R5's |

\* = mechanism reasoning + code proof, not execution; explicitly
labeled. † = mechanism complete here; scheduled operation is R5's.
- Posted is recorded only after a successful `Call`; failures never
  touch `state`. Retry scheduling is durable (River jobs in PG,
  `UniqueOpts(ByArgs)` prevents retry multiplication). No infinite
  SILENT loop exists (errors surface, `attempts` increments, River
  bounds each job); cross-sweep retry-until-posted is loud by design —
  an attempts cap + dead-letter is recommended R5 hardening (optional).

## 8. Dependency provenance and clean-checkout reproducibility

Adversarial question: can another developer, with no access to the
implementer's working directory, clone both repos at the recorded
commits and regenerate byte-identical vendor output? **Yes — proven.**

- Fresh clones: `slack-approvals@681b5da` + `slack-poc@732dba1` into
  `/tmp/d2clean` (sibling layout, both trees clean).
- `go mod vendor` in both modules → `git status --porcelain vendor/`
  empty in both; exit 0.
- `diff -r` of both vendor trees against the recorded commit: IDENTICAL
  (root and nested). Vendored `slack.go` == committed `732dba1` file.
- F1 is closed: provenance is committed, clean, and reproducible. The
  pre-existing framework absolute-`replace` pattern is unchanged and
  out of scope for this delta.

## 9. Regression and framework-boundary assessment

- P1 apply path intact: `commands.go`/`approval.go`/`app.go`/
  `delivery.go` untouched; Flow apply predicate is behavior-preserving
  on all reachable inputs (valid decisions unaffected; previously
  garbage-writing unreachable path now a no-op); `TxApproval` + binder
  revalidation unchanged; duplicate convergence re-proven by the
  unmodified `TestApprovalApplyOnce`.
- Timeout vs normal paths do not interfere (escalation requires
  failed/canceled Flow + pending row; worker on the separate
  `default` queue; no shared mutable state beyond the escalation row).
- No new authorization bypass: the added `approver2` static grant
  (`host/host.go:244`) is insufficient alone — fx grants + allowlist
  still deny (this layering is precisely what makes D2's test
  vacuous). TeamID change only ADDS a denial. No secrets in code,
  tests, logs, evidence, or ledger (gate + reviewer sweeps clean).
- Framework, references, policy, API v3, module identity: Miniapp
  Studio untouched, both reference checkouts verified untouched
  (re-run gate), no connector-policy change, no new verbs/sites
  (contract MATCH, same fingerprint), module path preserved, no new
  dependencies. Commit scope is exactly the remediations — no
  unrelated refactoring or silent architecture change.

## 10. Independently reproduced gate results

| Gate | Record | Reviewer reproduction |
|---|---|---|
| `go:build` | PASS | exit 0, fresh |
| `go:test` | PASS | exit 0, fresh `-count=1` |
| `miniapp:build` | PASS | exit 0, fresh |
| `miniapp:test` | PASS | exit 0, fresh `-count=1` |
| `test:integration` | PASS | exit 0, full suite (153.4 s): apply-once, escalation-durable, ingress-engine, delivery-guarantees (0.23 s), all refusal subtests |
| `signature:table` | PASS | 8/8, exit 0, fresh |
| `ack:latency` | PASS | exit 0, fresh |
| `contract:check` | PASS | MATCH `7c1c7ff7…` identical |
| `admit` | PASS | exit 0 |
| `sdk:vendor` | PASS | clean-clone re-vendor byte-identical, both modules |
| `security:secrets` | PASS | OK + reviewer-wide sweep clean |
| `refs:untouched` | PASS | OK |
| `live:click` | NOT RUN | exact command fail-closed (exit 1, pre-network), NOT RUN correct |

All 12 PASS results reproduced independently; nothing taken on trust.
Existing evidence output in `art_668744b3…` is consistent with these
reproductions.

## 11. Newly discovered defects

- **D1 (Low, docs)**: committed `docs/p2_report.md:22` retains the
  unconditional "posting exactly one escalation across retries". (Line
  23's "applies exactly once" concerns internal decision dedupe and is
  legitimate.) Resolutions: (a) dated correction addendum (new commit +
  re-record), or (b) Owner accepts the file as a superseded
  point-in-time record (zero commits; live documents already correct).
  Recommend (b). Same treatment for the two scenario-scoped test
  comments (`host/engine_test.go:171,368`, true in-test; qualify on
  next touch).
- **D2 (Medium, verification evidence)**: the R4 allowlist-negative
  test is vacuous (refused by the fx grant layer before
  `AuthorizeDecision`; proof in §5/R4). The allowlist code is correct;
  the REQUIRED PROOF is missing. Fix (test-only): INSERT the fx grant
  for `approver2` in test setup, assert the error indicates the
  allowlist. Requires a new commit + full 12-gate re-run (protocol:
  new commit retires evidence).
- Observation (not a finding): the `approver2` static grant lives in
  production `New()` for test purposes — fail-closed and harmless
  (fx layer denies), but test-only scaffolding ideally lives in tests.

## 12. Explicit R5 and live-click status

- R5 correctly NOT implemented and NOT required by this delta. No
  report, doc, or ledger entry claims a runnable service: seq 191,
  README, and the evidence header all state R5 is a separate pre-live
  increment. Retry deployment assumptions are honestly documented
  (sweeper entry point marked for the R5 service).
- `live:click` correctly NOT RUN (seq 190); fail-closed behavior
  re-confirmed; no URL, secret, config, deployment, or click occurred.
  No live readiness is claimed. R5 remains explicitly required before
  any public ingress exposure.

## 13. Final Reviewer disposition

**APPROVE WITH REMEDIATIONS.**

R1, R2, R3, R6, R-b, R-c, R-d: PASS. R4: PARTIAL — handler matrix
passes; the headline allowlist-negative case (D2) does not prove what
it claims. One small docs correction (D1) is also outstanding. No
structural, architectural, security, or behavioral blocker was found;
the shipped code is correct — what remains is one missing proof (D2)
and one stale sentence (D1). Rejecting over a vacuous test for
correct code would be disproportionate; approving outright would
certify an unproven security property. Hence conditional approval.

## 14. Smallest required next action

1. Implementer: test-only fix for D2 (fx grant + error-text assertion
   in `host/engine_test.go`) as one commit; re-run all 12 gates;
   record lifecycle + fresh evidence; request delta-confirm (a
   re-check of D2 + fresh gate outputs, not a full re-review).
2. Owner: resolve D1 via (b) documented acceptance (one line), or
   order the addendum folded into the D2 commit.
3. After delta-confirm: proceed to the R5 pre-live increment (service
   wiring + scheduled sweeper + attempts-cap/dead-letter hardening),
   its own review, and only then live authorization.

*End of delta report. Reviewer role only; no state was mutated in
Sidekick, in any repository, or in any running service.*
