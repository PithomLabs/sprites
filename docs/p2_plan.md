# P2 plan (for your approval before it becomes Owner intent)

## 0. First: close the two P1 evidence items (P1.1)

These are real gaps, not just reporting gaps, so they need a small follow-up commit and re-verification:

| Item | Actual status | To close |
|---|---|---|
| Timeout escalation | **Not implemented or tested.** The Flow's wait expiry ends the request terminally, but nothing posted an escalation and no test drove the expiry row. | Test: set `miniapp_wait_expiries.due` into the past, drive a resume turn, assert the workflow ends terminally and the host posts the escalation card. The Flow subset cannot branch on timeout, so the escalation lives in the host wiring - documented as such. |
| Block Kit | Blocks extension and three opaque-id buttons are implemented and tested (`TestCardBlocksCarryOnlyApprovalID`), but the card has **no risk** field. | Add `risk` to `StartInput` and the card, extend the test, and cite `miniapp/flow.go` + `host` tests in the report. |

Because a new commit retires earlier evidence, closing these requires re-running the 10 v6 gates and re-recording the results. That is the process cost of honesty; v6 stays the governing design.

## 1. P2 goal

Inbound Slack: the Owner presses a button in `#sprites`, the request is authenticated, the Slack user is mapped to a principal, and the same durable apply path from P1 runs - with the three-second acknowledgement honoured.

## 2. Decisions I need from you

1. **Signing-secret delivery.** Slack signs each request with the app signing secret. The connector gateway injects outbound tokens but does not verify inbound signatures. Options:
   - (a) Owner-authorized delivery of the signing secret to the Sprite deployment boundary, verified inside the Miniapp (matches your earlier public-URL constraint);
   - (b) Socket Mode (outbound WebSocket; needs an app-level token instead);
   - (c) framework growth-gate request for ingress verification.
   I recommend (a) with the secret treated exactly like any other credential: never in source, logs, artifacts or the ledger.
2. **Ingress shape.** Public Sprite URL with independent signature verification (recommended, per your earlier direction) versus Socket Mode.
3. **Slack app configuration.** Interactivity Request URL must be set in the Slack app settings - an Owner action - and I need the exact app/workspace to target.

## 3. Proposed architecture

```
Slack (Owner clicks Approve/Reject)
  |  POST https://<sprite>-<org>.sprites.app/slack/interactions
  v
HTTP service in the Sprite (new cmd, framework ingress helper)
  1. bound raw body (<=256 KiB), read once
  2. verify X-Slack-Signature v0 HMAC + X-Slack-Request-Timestamp window (5 min, hmac.Equal)
  3. parse application/x-www-form-urlencoded -> payload JSON
  4. validate team/channel, map Slack user id -> principal (explicit table)
  5. invoke approval.decide (Class A, one tx: dedupe + DeliverEvent)
  6. return 200 within the 3 s budget
  v
the P1 durable Flow applies the decision through TxApproval (unchanged)
```

- **Interaction identity**: `action_ts` + Slack user id + approval id (never `action_id` alone), used as the delivery event id.
- **Replay defence**: timestamp window plus the existing `approval_deliveries` dedupe.
- **Authorization**: a mapped identity is not permission; the per-approval approver allowlist and `TxApproval` revision check stay authoritative.
- **Acknowledgement**: the request path only verifies, maps and delivers (one short transaction); all Flow work is asynchronous. A test asserts the handler returns within the budget.
- **URL exposure**: `sprite url update --auth public` is a publication event; you confirm it and the app verifies every request regardless.

## 4. Work packages

- **W1** P1.1 evidence closure (timeout test + escalation, risk field, re-run v6 gates).
- **W2** Ingress service: `cmd/slack-ingress` in the approvals workspace, framework ingress helper, Slack adapter, bounded raw body.
- **W3** Signature verification library + table tests (valid, bad signature, stale timestamp, wrong team, oversized body, malformed payload).
- **W4** Identity mapping table + tests (unknown user, unauthorized approver, valid approver).
- **W5** Secret delivery per your decision (never logged).
- **W6** Public URL/service exposure after your confirmation.
- **W7** Engine test: signed request -> decide command -> flow apply once; duplicate click converges.
- **W8** Live test: one Owner click in `#sprites`, with your authorization.
- **W9** v7 design proposal (P2 scope + gates), your digest approval, then implementation and verification.

## 5. Draft v7 gates

`go:build`, `go:test`, `miniapp:build`, `miniapp:test`, `test:integration` (P1 apply + P2 ingress), `signature:table`, `ack:latency`, `contract:check`, `admit`, `sdk:vendor`, `security:secrets` (no signing secret or token material), `refs:untouched`, `live:click` (Owner-authorized).

## 6. What I need now

1. Approval of this P2 plan (then register it as Owner intent).
2. Answers to the three decisions in §2.
3. A switch out of Plan mode when you want me to start with W1 (closing the P1 evidence items) and the v7 proposal.
