# Slack Approvals P1

Miniapp Studio API v3 POC for durable human-in-the-loop approvals driven from Slack.

Design: `miniapp.design/v1` v6, digest `2bb57f01e6e438e97da78d485d32e65c0225dc0bb12d6f40a5ae696b471b3c06`,
Sidekick artifact `art_606db28de2ac840067b9fdbb`.
Approved implementer plan: `docs/plan_2way_p1.md`
(sha256 `77c21ee279f86567266101f5dd58e517d0dc72e8d2ac81109399ec50d12cd282`).

## Scope

P1 proves the outbound half of a durable approval:

- `approval.start` (Class A) starts the Flow and writes the opaque correlation row in
  **one** Writer transaction.
- `approval.request` (Class D Flow) posts a Block Kit card, `Wait`s for the declared
  approval, applies the decision with `TxApproval` (the engine revalidates the subject
  revision under lock), and posts the final state.
- `approval.decide` (Class A) resolves the opaque `approval_id`, deduplicates the event,
  and delivers it through `sdk.DeliverEvent` in the same transaction.

Inbound Slack is implemented by the application-owned ingress handler
(`host/ingress.go`): raw-body signature verification with a timestamp window,
form payload parsing, Slack user to principal mapping, and durable delivery
inside the three-second acknowledgement budget. The runnable service wiring
(R5), the public URL, the signing secret and a live click remain pending
explicit Owner authorization.

## Layout

```
miniapp/                    # the admitted Miniapp module
  app.go                    # App, capability ref, input types, specs
  approval.go               # approval signal declaration, authorizer, subject binder
  commands.go               # Class A registrations (and bound handlers)
  flow.go                   # Class D Flow registration (and bound handler), card
  offline_test.go           # registration, pinned ids, opaque-id card, decision wire
  crash_test.go             # K6 delivery survives restart (crash boundary)
  miniapp.json              # declared contract (derived, never hand-written)
host/                       # executor wiring, not admitted Miniapp code
  host.go                   # fx driver, execb host, durable runtime, fenced River runner
  manifest.go               # embedded Flow manifest
  approval_flow_manifest.json
  host_test.go / manifest_test.go / plan_digest_test.go
  engine_test.go            # tag integration: wait -> decide -> apply once, convergence
scripts/
  secret-scan.sh
docs/
  plan_2way_p1.md           # the Owner-approved plan (digest-pinned)
```

## Framework pin

Miniapp Studio **v0.2.2** from `/home/chaschel/Documents/go/miniapp-studio-0.2.2`
(read-only). Builds use vendored dependencies; the absolute `replace` paths are never
consulted with `-mod=vendor`.

## Running

```sh
(cd miniapp && go build ./... && go test ./...)
go build ./... && go test ./...

# engine integration (disposable PostgreSQL 18, FRESH database per run)
POC_DB_DSN_FILE=/tmp/slack-approvals-db-dsn go test -tags integration ./host/ -v -count=1
```

The integration database must be fresh: River queue state from an earlier failed run can
leave a job unclaimed. The DSN file is never printed.

## What is proven / not run

| Status | Claim |
|---|---|
| Proven on the engine | card Effect, `Wait` parking, decision delivery, `TxApproval` apply-once, revision bump, duplicate convergence, stale-revision and unauthorized refusals |
| Proven offline | registration contract, pinned capability identity, card carries only `approval_id`, decision wire parsing, Flow manifest fidelity, approved-plan digest |
| NOT RUN | a live Owner click; public URL publication; the runnable production ingress service (R5) |
| At-least-once | escalation delivery is at-least-once with durable retries; a duplicate is possible only when Slack accepted a post whose acknowledgement was lost |

## Notes

- The Flow handler is straight-line (flowtranslate subset): no branches, no package
  vars, no DB reads in `Load`. The subject view and the card are computed by the start
  command and carried in the Flow input.
- The decision wire is `<approval_id>|<decision>`: the approval id is required by the
  authorizer (per-approval allowlist) and the binder, and a plain string is the only
  payload a translated Flow can consume.
- `approval_id` is correlation only; the acting principal is authorized against
  `approval_approvers` and revalidated by `TxApproval`.
- `go mod tidy -e` is used because the pinned framework has a stale test-only import in
  `t1/river`; the build is unaffected.
