# Dedicated Slack ingress Sprite plan

Intent: seq 286 (`ent_9636762e1ae40ae1e0c3570b`) - Option 2 approved: provision a dedicated
Sprite named `slack-ingress`, preserve `hello` and its Ember service completely, continue the live
POC acceptance there. Governing design: v7 (`5de727e7…ac90b`). No v8.

## 1. Verified facts (read-only)

- Sprites in the org: `distance-ref-agent`, `hello` - the name `slack-ingress` is available.
- The `slack-miniapps` Custom Connector (`1CiPdMATD1XrAQdIyHlRgw`) has `access_policy.allow_all = true`,
  so the new Sprite can use it.
- `hello`'s `http` service (`ember-run`, port 8080) stays untouched.
- The two protected files are Sprite-specific and must be placed per Sprite.

## 2. Taskfile-first deliverables (`Taskfile.prod.yml`)

| Task | Behavior |
|---|---|
| `prod:sprite:create` | idempotent: if `sprite list` lacks `slack-ingress`, run `sprite create slack-ingress --skip-console`; else no-op |
| `prod:sprite:binary` | build the ingress binary on the host (`go build -o bin/slack-ingress ./cmd/slack-ingress`) |
| `prod:sprite:sync` | push the binary, scripts, `service.env` and workspace sources to the Sprite |
| `prod:sprite:preflight` | protected-file permissions in the target Sprite, then `slack-ingress -check` (config, PostgreSQL 18, migrations) |
| `prod:sprite:service` | create or restart the supervised `slack-ingress` service on port 8080 (idempotent) |
| `prod:sprite:verify` | `/healthz` and `/readyz` on the Sprite, plus a restart-and-recheck recovery step |
| `prod:sprite:url` | publish the URL only after readiness (`sprite url update --auth public`) |
| `prod:sprite:rollback` | stop the service and restore URL authentication |
| `prod:sprite:deploy` | aggregate: create -> sync -> preflight -> service -> verify |

All tasks take `SPRITE` (default `hello`; the new flow uses `SPRITE=slack-ingress`) and are
idempotent and fail closed. No task prints a credential.

## 3. Owner-only actions

1. Place the protected files in `slack-ingress` after `prod:sprite:preflight` publishes the paths:
   `/home/sprite/secure/neon-dsn` and `/home/sprite/secure/slack-signing-secret` (0700 dir, 0600 files).
2. Set the Slack Interactivity Request URL to the new public URL once it is established and ready.

No CLI requests: every technical step runs through a task.

## 4. Verification

- PostgreSQL 18 (`SELECT version()`) and migrations through `-check`.
- Gateway resolves to `slack-miniapps` inside the new Sprite.
- Health and readiness on port 8080; service restart recovery.
- Secret scan; no credential in logs or evidence.
- Fresh evidence artifact and independent Reviewer confirmation.

## 5. Sequence

1. Approve this plan.
2. Implement the tasks and run `prod:sprite:create` (idempotent).
3. `prod:sprite:preflight` publishes requirements; Owner places the files.
4. `prod:sprite:deploy`, then `prod:sprite:url`.
5. Owner sets the Request URL.
6. Approval created, Owner click, live acceptance, evidence, Reviewer.

## 6. Boundaries

No change to `hello` or Ember; no framework or API contract change; no public URL before readiness;
no live click without the Owner; at-least-once external delivery, exactly-once internal decision.
