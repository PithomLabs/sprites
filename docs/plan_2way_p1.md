# Implementer plan - P1 two-way Slack approvals (intent seq 135, design v6)

## Current state (reconcile first)
- Sidekick: design v6 approved (`art_606db28de2ac840067b9fdbb`, `2bb57f01…b3c06`), `implementation.started` recorded as `ent_f3a9cf16d0c89e52a644da69` (#139) with commit `1dc652ef62e8b0424210292899963fe58a4703b6`.
- Git: `/home/chaschel/Documents/go/sprites/slack-approvals` exists (root host module + nested `miniapp/` module, initial commit only). Working files `miniapp/app.go` and `miniapp/approval.go` are uncommitted work in progress.
- Reference checkouts unchanged (`refs:untouched` digests still match).

## The one design problem discovered and its resolution

`flowtranslate` accepts only straight-line code plus `if err != nil { return … }`; an `if` that posts an escalation card is rejected ("branches need the future Branch verb"). Resolution that keeps AC9 inside the subset:

1. `post-card` Effect
2. `await-decision` Wait
3. `post-status` Effect - text from a **pure helper** (`statusText(decision, werr)`): "decision approve received" or "approval expired - escalating"
4. `if werr != nil { return "", werr }` (allowed form; the timeout ends the Flow terminally with the escalation already posted)
5. `apply-decision` TxApproval
6. `post-final` Effect

This stays straight-line, keeps the applying Tx after the Wait site, and gives the timeout path its escalation card without a branch.

## Work packages

**W1 - Miniapp (`miniapp/`, admitted module)**
- `app.go`: `App`, `SlackBotPost` ref, input types, specs, expiry.
- `approval.go`: `ApprovalSignal = sdk.Approval[DecisionRequest, string, SubjectView](…, RequirePermission("approval.decide"), Expires(1h), Authorize(AuthorizeDecision), BindTo(BindApprovalSubject))`; `AuthorizeDecision` checks the approver allowlist against the DB; `BindApprovalSubject` returns the subject revision and row lock.
- `commands.go` (Class A workflow): `StartRef` - one Writer tx: `sdk.Start` then insert `approval_requests` (correlation row); `DecideRef` - lock the row, reject stale revision or non-pending state, insert `approval_deliveries` with `ON CONFLICT DO NOTHING`, then `sdk.DeliverEvent` only if newly inserted.
- `flow.go` (Class D workflow): `FlowRef` registration literal with the six sites above plus `RunFlow`, the identical bound handler; `TxApprovalAs` calls `applyDecision`, which re-locks the row, re-checks revision/state, updates state + bumps revision, and records the applied decision.
- `delivery.go`: durable contract binding (`t1/durable` memory store for the offline lane).
- `miniapp.json`: workflow A (`commands.go`, `app.go`, `approval.go`, substrate go, target machine) and workflow D (`flow.go`, `delivery.go`, `app.go`, `approval.go`, substrate pgnative, target machine); `allow_modules`: own module, sdk, kernel, t1; contract derived by the Studio CLI.

**W2 - Host (`host/`, deployment wiring)**
- Mirror the framework's `newFlowWorld`: pool from `POC_DB_DSN_FILE`, River + kernel + durable + execa/fx/execb migrations, truncation, grants, `fx.NewDriver`, `execb.NewHost`, Slack capability bound from `../slack-poc/miniapp` via `fx.NewConn` (httptest origin for tests, gateway origin for a live card), `tdurable.NewRuntime` + `BindFlowRuntime`, `BindFlow` with the manifest from `studio flow check --emit-manifest`, `BindApproval`, `BindRiverClient`, `execa.New` with `Deliver: host.DeliverHookFor`, River flow worker, `RunApproval` helper (invoke start, deliver decide).
- `host_test.go`: manifest fidelity (embedded manifest == `flowtranslate.TranslateSource(flow.go)`), declaration/mirror validation.
- `engine_test.go` (tag `integration`): start → card → parked; approve applies once and bumps revision; duplicate converges; stale revision voided; non-approver refused; timeout escalation via the expiry row.

**W3 - Slack card**
- Extend the connector POC's `PostReq` with optional `Blocks` (Block Kit) - the only shared-code change, committed in `slack-poc`.
- Card: subject, revision, digest, risk; three buttons whose values are **only** `approval_id`.

**W4 - Tests and gates**
- Offline (both modules), engine integration on Docker PG18, contract check, admission, vendor idempotence, secret scan, refs untouched - the exact 10 gates of v6.
- Evidence artifact with values (commit, plan digest, manifest digest, ref HEADs) and 10 verification results.

**W5 - Completion**
- Commit, `implementation.commit.recorded`, run the 10 gates, upload evidence, record results, `implementation.completed`, report.

## Open decisions to confirm
1. The timeout resolution (two cards: status then final) - accept?
2. Does P1 post the live card to `#sprites` (Owner-authorized), or only against the Slack double in the engine test?
3. Approver seed for the POC: the Owner's Slack user `U0CNAKDLWRY` mapped to principal `owner`?

Nothing further will be written while I am in Plan mode; switch me out and I will execute W1-W5.


## Review



APPROVED

**No structural blockers. P1 is approved for implementation.**



The plan preserves the approved design v6 and keeps the implementation within the established Miniapp Studio and Sidekick boundaries.

The important architectural decisions are sound:

- **Flow:** The straight-line sequence resolves the `flowtranslate` limitation without introducing unsupported branching. The approval transaction remains after the Wait site, and timeout handling posts the escalation before terminating.&#x20;

  plan_2way_p1(1).md

- **Correctness:** Revision checks, pending-state checks, idempotent delivery insertion, and a second transactional validation before applying the decision provide the right protections against duplicate, stale, and concurrent approvals.&#x20;

  plan_2way_p1(1).md

- **Separation:** Miniapp business logic, host/runtime wiring, and the Slack connector change have distinct responsibilities. The plan does not require expanding Sidekick.&#x20;

  plan_2way_p1(1).md

- **Verification:** The proposed offline, PG18 integration, admission, contract, vendor, secret-scan, and reference-integrity gates provide an appropriate completion standard.&#x20;

  plan_2way_p1(1).md



**Execution directives:**

1. Reconcile the existing `implementation.started` record, commit, worktree, and reference digests before modifying anything.
2. Ensure `approval_deliveries` persistence and `sdk.DeliverEvent` are atomic, either in the same transaction or through a durable retryable mechanism. A committed deduplication record must never cause an event to be permanently lost.
3. Verify that Slack interactive requests are authenticated and that the verified Slack user is mapped to the principal used by the approval authorization checks. Do not trust the button's `approval_id` as proof of identity.
4. Use the Slack double for integration testing. **Do not post to&#x20;**`#sprites`**&#x20;without explicit Owner authorization.**

The three open decisions do not prevent approval: accept the timeout design, keep live posting disabled by default, and use the Owner principal as the initial allowlisted approver.

**Final verdict: APPROVED — proceed with W1–W5 under the existing Sidekick implementation process.**