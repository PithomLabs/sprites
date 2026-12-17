# Independent Review Report — P2 Slack Approvals (v7)

## 1. Reviewer identity and review record

- **Role**: Reviewer (Sidekick read-only role).
- **Credential used**: `sidekick/.cache/credentials/reviewer` (0600, Core
  `http://127.0.0.1:8791`). Token never read or printed.
- **Implementer credential**: never used, never read.
- **Ledger writes attempted**: none (reviewer holds no append/upload
  permission; per Sidekick AGENTS.md §5 there is no review event vocabulary,
  so this written report to the Owner IS the recorded disposition).
- **Independence**: every finding below comes from direct inspection of the
  target tree, the ledger, and the artifacts, plus independent re-execution
  of the gates. No implementer claim was accepted without corroboration.
- **Constraints honoured**: read-only (no file in any repo was created,
  modified, or deleted); no secret handled; no live Slack action; no service
  deployment or configuration change; worktree left exactly as found.

## 2. Target commit and verified worktree state

- **Repository**: `/home/chaschel/Documents/go/sprites/slack-approvals`
- **Target commit**: `21072d209601c2f5a9027cf79843b34b812a8ba4`
  (`style: gofmt ingress`, 2026-12-17 21:53:21 +0800). Verified with
  `git rev-parse HEAD`: exact match.
- **Parents**: `1e81ce3` (P2 feature commit), `8fd66e6` (P1 baseline).
- **Worktree**: tracked tree is clean (`git diff HEAD` empty, no stash).
  Two untracked files are NOT part of the commit and were treated as
  review inputs only: `docs/p2_report.md` (implementation report) and
  `docs/prompt.md` (this review's prompt).
- **P1 baseline intact**: `8fd66e6` unchanged; v6 `implementation.completed`
  (seq 154) undisturbed; no history rewrite anywhere.

## 3. Governing design and plan digests

| Item | Identity | Digest / check |
|---|---|---|
| Engagement | `62b44e67-…-8153` ("Acme") | single engagement |
| v7 proposal | seq 157 `ent_53577d33…` | matches approval |
| v7 design artifact | `art_5c7816528e8cee97edebb509` | `5de727e7…d92d7ac90b` re-hashed OK |
| v7 approval | seq 158 `ent_e713935b…` | matches latest proposal |
| v7 plan digest | recomputed from artifact | `d9ed77fd…38e0a2` matches all 13 gate records |
| P1 plan | `docs/plan_2way_p1.md` | `77c21ee2…12cd282` matches test constant + evidence |
| P2 plan | `docs/p2_plan.md` | `1287a707…4aa3a577` matches evidence |
| P2 plan review | `docs/p2_plan_review.md` | APPROVED, 3 decisions + 3 requirements |

Note: the v7 `design.baseline.proposed` entry is seq 157
(`ent_53577d33e53cfc16ede07e02`); seq 156 is the architect's
`design.analysis.appended`. Both were read. Latest proposal == latest
approval (artifact id, digest, version 7 all agree).

## 4. Evidence artifact identity and integrity

- **Artifact**: `art_9c82ae67e24f0891de3944b6`, 8094 bytes, ASCII text.
- **Integrity**: fetched as reviewer; `sha256sum` =
  `4f733b82722e643ddc983d9efd3aaf224a2ca58c985b06686d9b1367e59a07f2`,
  identical to the `evidence_sha256` cited in all 13 gate records
  (seq 161–173) and to the `…a07f2` suffix in `p2_report.md`.
- **Content cross-check**: commit, design digest, plan digest, both plan
  digests, framework pin (v0.2.2), module path, skill manifest digest
  (`16c80e9f…`, matches the CURRENT working-tree manifest — see F1),
  both reference HEADs/tree digests (match the re-run `refs:untouched`
  gate), and per-gate output. The `live:click` section records the
  fail-closed `t.Fatal` output (exit 1) while the gate record correctly
  says `not_run` — honest, non-passing treatment.
- **Ledger lifecycle** (all payloads read): `implementation.started`
  seq 159 (`ent_48e1f6d4…`, v7 digest, base `8fd66e6`) →
  `implementation.commit.recorded` seq 160 (`ent_1e348c65…`, target
  commit, changed areas include "module path") → 13
  `verification.result.recorded` seq 161–173 → `implementation.blocked`
  seq 174 (`ent_1b0f7391…`, live gate outstanding). No
  `implementation.completed`, no deviation record, no owner deployment
  authorization — all correct for the current state.

## 5. Review methodology and inspected areas

- Sidekick cold start per AGENTS.md §4 as reviewer: snapshot, full ledger
  (seq 1–174 in two pages), latest-approval check, artifact fetch with
  digest re-computation (design SHA-256 and plan-digest algorithm both
  re-implemented independently and matched), Git reconciliation.
- Full read of every non-vendor source file at the target commit:
  `host/host.go`, `host/ingress.go`, `host/engine_test.go`,
  `host/ingress_test.go`, `host/ingress_live_test.go`,
  `host/manifest.go`, `host/manifest_test.go`,
  `host/plan_digest_test.go`, `miniapp/app.go`, `miniapp/approval.go`,
  `miniapp/commands.go`, `miniapp/flow.go`, `miniapp/delivery.go`,
  `miniapp/offline_test.go`, `miniapp/crash_test.go`,
  `miniapp/miniapp.json`, both `go.mod`/`go.sum`, both
  `scripts/*.sh`, `README.md`, all of `docs/`.
- Complete `8fd66e6..21072d2` diff review (functional files and
  manifests; vendor spot-checked plus byte-compared, see §7).
- Independent re-execution of all 12 passing gates with the exact plan
  commands (plus fresh `-count=1` runs where the plan command permits
  caching); `sdk:vendor` reproduced in a `/tmp` clone so the target
  tree was never written to; `live:click` executed once to confirm
  fail-closed behaviour (no network reached — it exits before dialling).
- Sibling-repo impact analysis: `slack-poc` working tree vs HEAD vs
  vendored copies (byte-compared); reference checkouts re-verified via
  the pinned gate; ledger and artifacts pattern-scanned for secret
  material (none found).

## 6. Findings

Severity: High (blocker) / Medium (must remediate) / Low (should remediate).
No High findings. Categories: (1) structural, (2) security/correctness,
(3) governance/scope, (4) verification evidence, (5) Owner-operational,
(6) non-blocking.

### F1 — Vendored Slack module derives from uncommitted sibling-repo changes (Medium; cat. 3+4)

- **Where**: `vendor/pithom.dev/slack-poc/miniapp/slack.go` and
  `miniapp/vendor/…/slack.go` (both modules) vs
  `../slack-poc/miniapp/slack.go` (uncommitted) vs slack-poc HEAD
  `f7216a9` (committed).
- **Evidence**: slack-poc working tree has 3 uncommitted modifications
  (`miniapp/slack.go`, `skills/…/MANIFEST.sha256`,
  `skills/…/anti-patterns-and-lessons.md`, mtimes 20:12–20:40 +0800,
  before the 21:53 P2 commit). Committed `PostCap.Call` marshals only
  `{channel, text}` — Block Kit blocks are silently dropped; the
  uncommitted edit adds `postBody()` which sends `blocks` when present.
  Both vendored copies are byte-identical to the MODIFIED worktree
  (`diff -q` clean) and differ from HEAD. The evidence skill-manifest
  digest `16c80e9f…` likewise pins the modified manifest.
- **Impact**: the target commit builds, tests, and behaves correctly
  TODAY, and `sdk:vendor` passes TODAY — but only because the dirty
  worktree is still present. On any clean checkout
  (slack-poc@`f7216a9`), re-vendoring would silently drop Block Kit
  support (all tests still pass — the loopback double never asserts
  block content) and `sdk:vendor` would fail. The change is undisclosed
  (`p2_report.md` and seq 160 changed-areas omit it; no ledger record;
  the `refs:untouched` gate does not cover slack-poc).
- **Remediation R1** (required): commit the slack-poc changes in the
  slack-poc repo under its own review; record the resulting repo+commit
  as the provenance of the vendored bytes; re-run `sdk:vendor` to
  confirm byte-identical output. No slack-approvals source change is
  expected if bytes are identical.

### F2 — Failed escalation post is permanently lost (Medium; cat. 2)

- **Where**: `host/host.go:451-471` (`EscalateIfExpired`).
- **Evidence**: the `(approval_id, revision)` claim row is INSERTed
  (auto-commit) BEFORE the Slack post. If the post fails (network,
  gateway error, 429), the function returns `(false, err)` but the row
  remains with `posted_ts=''`. Every later call/retry hits
  `ON CONFLICT DO NOTHING` → `RowsAffected()==0` → returns
  `(false, nil)` WITHOUT posting. The "exactly one escalation across
  retries" claim (report §Delivered, AC14) therefore holds only when the
  first post succeeds; on first-post failure the escalation becomes
  ZERO with a success-looking row and no sweeper. `TestTimeoutEscalationDurable`
  (`host/engine_test.go:157-227`) exercises only the success-path retry.
  (Also noted: the function currently has no production caller — only
  the test calls it — consistent with this POC's test-driven Engine,
  but the mechanism defect must be fixed before any production use.)
- **Remediation R2** (required): on post error, DELETE the claim row so
  a retry can re-claim (at-least-once; document the tradeoff), and add
  a failure-path test with a failing Slack double asserting a retry
  posts. Alternative (weaker, needs explicit design sign-off): document
  at-most-once semantics in the design and the report.

### F3 — Interaction event id omits the approval id (Low; cat. 2 minor)

- **Where**: `host/ingress.go:154-155` (`eventID := "slack:"+user+":"+action_ts`);
  comment on line 154 claims "action_ts + user + approval".
- **Evidence**: the approved P2 plan §3 prescribes
  "`action_ts` + Slack user id + approval id". The code omits
  `action.Value`, and `host/ingress_test.go:124-127` pins the
  approval-less form. A collision needs one user acting on two
  approvals within the same Slack microsecond timestamp — practically
  infeasible via UI, but the plan-explicit component is missing and the
  comment misdescribes the code.
- **Remediation R3** (required, one line + test update): include the
  approval id in `eventID` (e.g. `"slack:"+user+":"+approval+":"+ts`).
  Duplicate deliveries still converge (same approval on retry).

### F4 — Required refusal branches have no tests (Medium; cat. 4)

- **Where**: `host/ingress.go:99-141` handler branches;
  `miniapp/approval.go:58-76` allowlist-negative path.
- **Evidence**: design test plan T19 requires "valid, bad signature,
  stale timestamp, wrong team, malformed payload, oversized body", and
  AC17 requires wrong-team/oversized/unauthorized refusals. The
  signature TABLE covers only `VerifySlackSignature`. At handler level,
  `TestIngressRefusals` covers bad signature, unknown user, and failed
  delivery — but NOT wrong team (403), disallowed channel (403),
  malformed payload (400), oversized body (413), or non-POST (405).
  The per-approval allowlist negative path (framework-authorized
  principal absent from `approval_approvers`) is also untested: the
  engine "intruder" case (`host/engine_test.go:110-114`) fails earlier
  at execa static authz, never reaching `AuthorizeDecision`. All
  branches are CORRECT on inspection — this is missing required
  evidence, not a behaviour defect.
- **Remediation R4** (required): add handler-level table cases for the
  five uncovered statuses plus one engine case with an allowlisted-
  principal-not-on-this-approval decision asserting refusal.

### F5 — No runnable ingress service; live gate blocked on implementer work too (Medium pre-live; cat. 3+5)

- **Where**: repository root (no `cmd/`, no `main`, no service config).
- **Evidence**: plan work package W2 promises "`cmd/slack-ingress` in
  the approvals workspace". `NewIngressHandler` (`host/ingress.go:94`)
  is called only from tests; nothing listens, nothing wires production
  `Revision`/`Decide` deps (Neon substrate, secret from the boundary,
  River workers, no test TRUNCATE). `TestLiveOwnerClick` assumes a
  deployed service at `POC_INGRESS_URL`. The report's live-blocker list
  names only Owner actions and omits this implementer-side prerequisite.
- **Remediation R5** (required BEFORE `live:click`, not before accepting
  this increment): add, review, and gate the service wiring; amend the
  live-blocker list to include it.

### F6 — README is P1-stale and carries a digest typo (Low; cat. 6)

- **Where**: `README.md:1-24` ("Inbound Slack … is P2 and is not
  implemented here" — now false); line 8 digest `…d0cc72e8…` vs the
  true approved `…d0dc72e8…` (typo predates P2, present in `8fd66e6`;
  the authoritative test constant, ledger, and evidence are correct).
- **Remediation R6** (required, docs-only): refresh README for P2/v7 and
  fix the typo.

### G1 — Module rename has indirect-only Owner authorization (governance note; cat. 3)

- The rename `pithom.dev/slack-approvals` → `github.com/PithomLabs/sprites`
  (both modules) is technically complete and consistent: zero
  stragglers, both `go.mod` files, `miniapp.json` allow-list, all
  imports, and both vendor trees agree; all 12 gates pass on the new
  path; no namespace collision (the path is otherwise unclaimed).
- Authorization chain: architect analysis seq 156 states it was
  "Owner-requested … recorded in implementation, not in the design
  contract"; the Owner-approved v7 design deployment note names the new
  module "after the Owner-requested rename"; seq 160 changed-areas
  lists "module path". BUT the approved P2 plan never mentions a
  rename, and no Owner-authored ledger entry (intent/answer/approval)
  records the request itself — the Owner approved a design that
  *references* the rename, which is indirect authorization.
- **Remediation R0** (required, Owner action, no code): Owner explicitly
  acknowledges the rename (e.g. an `owner.answer.recorded` or intent
  line) so the record does not rest on a hearsay note.

### Non-blocking recommendations (cat. 6)

- **R-a**: map terminal `BusinessError` refusals (stale, unauthorized,
  already-decided) to a non-retryable response instead of 500, to avoid
  Slack retry storms. Safe today (retries converge); operationally noisy.
- **R-b**: strengthen `ack:latency` evidence with a real-DB timing (e.g.
  assert elapsed around the signed request in
  `TestIngressAppliesThroughEngine`). Practical risk is nil (a local tx
  is ms against a 3 s budget with no Flow work in path).
- **R-c**: harden the Flow's decision parse (`miniapp/flow.go:52,89`:
  `parts[1]` without a length check). Protected upstream today (the
  authorizer validates via `SplitDecision` before any resume), but
  defence-in-depth is cheap.
- **R-d**: fail closed on empty `TeamID` config (empty team + empty
  config currently passes the 403 check); validate wiring at startup.
- **R-e**: record a terminal `expired` state on the approval row after
  escalation (it stays `pending` while the Flow is failed/canceled).
  Late decisions are still refused via the settled Flow; this is
  operator legibility.
- **R-f**: remove or use the dead `approval_decisions` table
  (pre-existing P1, untouched by P2) and the dead loop in
  `host/host.go:154-156`.

### Areas verified clean (no finding)

- P1.1 risk card (field + test), escalation dedupe key `(approval_id,
  revision)`, real-PG expiry-row test, success-path retry behaviour.
- HMAC v0 over the raw body before parsing, 5-minute two-sided window,
  `hmac.Equal`, 256 KiB single-read bound, team/channel enforcement,
  explicit user→principal map, unknown-user no-action, per-approval
  allowlist + `TxApproval` revalidation intact, no secret material in
  source, tests, logs, evidence, or ledger (pattern-scanned all).
- Durable path: `SELECT … FOR UPDATE` serialization, `(approval_id,
  event_id)` dedupe with same-tx `DeliverEvent`, duplicate convergence
  (logical-key replay + dedupe branch), stale/unauthorized refusal,
  200-only-after-commit, 500-on-failed-delivery, async Flow via River,
  crash-between-commit-and-ack converging via retry.
- P1 apply path byte-unchanged (`approval.go`, `commands.go`,
  `delivery.go`, Flow apply block, `miniapp.json` contract fingerprint
  `7c1c7ff7…` identical to P1).
- Framework boundary: application-owned ingress helper (no
  `runtime/ingress` import, no new framework primitive), Miniapp logic
  in API v3, `policy.Default()` untouched, Miniapp Studio and both
  reference checkouts verified untouched via the re-run pinned gate.

## 7. Verification results (independently reproduced)

All 12 PASS results were reproduced by the reviewer with the exact plan
commands; the 13th was confirmed NOT RUN / fail-closed. "Fresh" marks
runs with `-count=1` beyond the plan command.

| Gate | Record | Reviewer reproduction |
|---|---|---|
| `go:build` | PASS | exit 0 reproduced (+ fresh unit run below) |
| `go:test` | PASS | exit 0, exact cmd (cached) + fresh `-count=1` exit 0 |
| `miniapp:build` | PASS | exit 0 reproduced |
| `miniapp:test` | PASS | exit 0 reproduced + fresh `-count=1` exit 0 |
| `test:integration` | PASS | full suite PASS twice (153.1 s, 153.2 s, exit 0) |
| `signature:table` | PASS | 8/8 subtests PASS, exit 0 |
| `ack:latency` | PASS | PASS (0.00 s), exit 0 |
| `contract:check` | PASS | MATCH `7c1c7ff7…` identical, exit 0 |
| `admit` | PASS | PASS, exit 0 |
| `sdk:vendor` | PASS | reproduced in a `/tmp` clone: both modules re-vendor byte-identical, status clean |
| `security:secrets` | PASS | OK reproduced; plus reviewer-wide pattern scan: clean |
| `refs:untouched` | PASS | OK reproduced |
| `live:click` | NOT RUN | exact command exits 1 with the recorded fail-closed message; no network reached |

Inspected (not re-executed) existing evidence: the per-gate output
captured in `art_9c82ae67…` is consistent with the reproductions
(same tests, same MATCH/PASS markers, same fail-closed text).
No gate result was taken on trust.

## 8. Module identity change assessment

- **Necessity**: none technical was established; the recorded reason is
  "Owner-requested" (architect analysis seq 156). The old path built
  fine. This is a cosmetic/organizational rename, not a structural need.
- **Authorization**: indirect (see G1) — referenced in Owner-approved
  design text and the commit record, absent from the approved plan and
  from any Owner-authored entry. Needs explicit Owner acknowledgement
  (R0), not a code revert.
- **Boundaries/consistency**: correct. Both modules renamed together,
  `replace` directives updated (`./miniapp`, `../slack-poc/miniapp`,
  absolute framework pins unchanged), `miniapp.json` allow-list
  updated, zero old-path stragglers, vendor trees consistent,
  contract fingerprint unchanged, all gates green.
- **Coupling/conflicts**: none found. The new path collides with
  nothing; the abandoned `pithom.dev/slack-approvals` path has no
  remaining references; the `pithom.dev/slack-poc` reuse is unchanged.

## 9. Architectural boundary assessment

- Slack specifics live in the adapter/host boundary (`host/ingress.go`,
  `EscalateIfExpired`, reused `slack.bot.message.post` capability):
  correct placement, explicitly blessed by the approved plan ("the
  escalation lives in the host wiring").
- Business logic uses Miniapp API v3 exclusively (`sdk.Command`,
  `sdk.Flow`, `sdk.Wait`, `TxApprovalAs`, `DeliverEvent`, declared
  approval with authorizer/binder/expiry): verified by read, contract
  MATCH, admission PASS, and manifest fidelity test.
- Authorization and transactional effects remain in the
  framework/runtime + Miniapp authorizer path, byte-unchanged from P1.
- Host SQL touches only POC-owned tables plus framework status reads
  (`miniapp_wait_expiries`, `durable_workflows`), consistent with the
  P1-approved host pattern — no framework responsibility migrated.
- No Miniapp Studio framework expansion (application-owned helper
  branch of R13; no `runtime/ingress` import, no framework file
  touched), no connector-policy change (`policy.Default()` throughout),
  Miniapp Studio and both reference checkouts verified untouched.
- The one boundary-adjacent concern is F1 (uncommitted sibling-repo
  content inside vendor/), which is a provenance/governance issue, not
  a boundary violation: the reused module and the vendoring mechanism
  are themselves the approved pattern.

## 10. Explicit treatment of the unexecuted live-click gate

- `live:click` is correctly recorded as `not_run` (seq 173) and the
  implementation correctly reports itself `blocked` (seq 174). This is
  NOT counted as an implementation defect.
- The reviewer confirmed the gate fails closed without prerequisites
  (exact command → `t.Fatal`, exit 1, no network traffic) and that no
  live Slack message, URL publication, secret delivery, or app
  configuration occurred in this cycle. Complete end-to-end live
  acceptance is therefore NOT claimed — by the implementer or by this
  review.
- The outstanding prerequisites are: (a) Owner authorization + actions
  (publish ingress URL, deliver signing secret at the deployment
  boundary, configure the Slack Request URL, authorize one click), AND
  (b) the implementer-side service wiring F5/R5, which must be added,
  reviewed, and gated before the live gate can run. The report's
  blocker list should be amended to include (b).

## 11. Final Reviewer disposition

**APPROVE WITH REMEDIATIONS.**

The P2 implementation faithfully implements the approved v7 design:
the security-critical ingress path, the durable decision path, the
P1.1 closures, and the framework boundaries are all correct as built,
and all 12 reported PASS results were independently reproduced. There
are no structural, architectural, or security blockers, and the unrun
live gate (Owner-controlled) is correctly excluded from the verdict.

Approval is conditional on the required remediations in §12. None of
them reopens settled architecture; together they close a real
correctness gap (F2), required evidence gaps (F4), a provenance gap
(F1), a plan-fidelity nit (F3), a pre-live completeness gap (F5), docs
(F6), and a governance acknowledgement (G1/R0).

## 12. Required remediations and evidence regeneration

| ID | Remediation | Evidence to regenerate |
|---|---|---|
| R0 (G1) | Owner acknowledges the module rename on the record | Owner entry; no code |
| R1 (F1) | Commit slack-poc changes under own review; record provenance; re-run `sdk:vendor` | `sdk:vendor` confirmation (bytes expected identical) |
| R2 (F2) | Fix escalation post-failure handling + failure-path test | new commit → all 12 gates (new commit retires prior evidence per protocol) |
| R3 (F3) | Include approval id in event id + update assertion | same new commit, same re-run |
| R4 (F4) | Add refusal/allowlist-negative tests | same new commit, same re-run |
| R6 (F6) | Refresh README, fix digest typo | same new commit (docs), same re-run |
| R5 (F5) | Service main + production wiring, reviewed and gated — BEFORE live | separate pre-live increment + its gates |

R2+R3+R4+R6 should land as ONE implementer commit with a full 12-gate
re-run and a new evidence artifact; the reviewer then performs a delta
re-review of that commit before the Owner authorizes live prerequisites.
R-a–R-f remain optional recommendations.

## 13. Recommended next authorized action

1. Owner records R0 (rename acknowledgement) — one ledger line, no code.
2. Implementer lands the R1–R4+R6 remediation commit, re-runs all 12
   gates, uploads the new evidence artifact, and requests delta review.
3. Reviewer confirms the delta (re-check F1–F4/F6 + fresh gate outputs).
4. Owner then decides on live authorization: service wiring (R5) review
   first, then URL publication, secret delivery, Request URL
   configuration, and the authorized click — after which `live:click`
   can run and `implementation.completed` can be requested.

*End of report. Reviewer role only; no state was mutated in Sidekick,
in any repository, or in any running service.*
