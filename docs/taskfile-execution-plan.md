# Taskfile-first execution plan

Intent: seq 262 (`ent_6113b1d887c83b1099cb98bf`) - approval of the live acceptance implementation
plan (`3969d450…f7e6`) plus the mandatory Zero-CLI / Taskfile-first directive. Governing design:
v7 (`5de727e7…ac90b`). No v8.

## 1. Directive restated

The Owner operates through approved decisions, protected-credential placement, Slack app
settings and the approval click only. Every technical operation runs through a documented,
idempotent, fail-closed Taskfile task; missing tasks are created first. Tasks never print or
persist credentials.

## 2. Deliverables

### Taskfiles in `slack-approvals`
- `Taskfile.yml` (root): includes the two files and carries no logic.
- `Taskfile.dev.yml`: `build`, `test`, `miniapp:build`, `miniapp:test`, `integration`, `contract`,
  `admit`, `vendor`, `secrets`, `refs`, `skills` (all repeatable, idempotent).
- `Taskfile.prod.yml`:
  - `preflight` - configuration, protected-file permissions (no contents), PostgreSQL 18
    version, gateway discovery, contract and admission.
  - `deploy:sync`, `deploy:build`, `deploy:service`, `deploy:verify` (health and readiness).
  - `url:publish`, `url:restore`.
  - `approval:create`.
  - `live:acceptance`.
  - `evidence:generate`.
  - `rollback` - stop the service, restore URL auth to the previous value.

### Scripts (thin, safe, under `scripts/`)
`preflight.sh`, `protected-files.sh` (stat-only permission and ownership checks),
`deploy.sh`, `service.sh`, `url.sh`, `approval-create.sh`, `evidence.sh`, `rollback.sh`.
Every script fails closed, is idempotent where possible and prints results, never secrets.

## 3. Owner-only actions (no CLI requests)

| Action | Interface |
|---|---|
| Place the Neon DSN file and the Slack signing-secret file | secure file interface; exact paths and permissions are published by the `preflight` task output |
| Configure the Slack Interactivity Request URL | Slack app UI |
| Perform the approval click in `#sprites` | Slack UI |

## 4. Sequence

1. Author the Taskfiles and scripts; run `task dev:secrets`, `task dev:refs`, `task dev:skills`.
2. W0: record the Reviewer approval of `0bfd029` and close the FR-3/FR-4 lifecycle.
3. W1: one bounded commit - `SLACK_SIGNING_SECRET_FILE` custody (0600 enforced), startup
   `SELECT version()` PostgreSQL 18 check, bounded pool, tests.
4. `task prod:preflight` - then ask the Owner to place the two protected files at the published
   paths; re-run until green (permissions only, never contents).
5. `task prod:deploy:*`, `task prod:url:publish`, Owner configures Slack, `task prod:approval:create`.
6. Owner clicks; `task prod:live:acceptance`; `task prod:evidence:generate`.
7. Record `live:click` PASS, independent Reviewer assessment, `implementation.completed`.

## 5. Verification
The 13 v7 gates plus the live click; both approved plan digests (`aa3d4ca3…`, `3969d450…`) and
this document's digest pinned by a test.

## 6. Boundaries
No framework change, no v8, no API contract change, no unrelated refactoring. At-least-once
external Slack delivery; exactly-once internal decision application. Any failed security or
correctness gate stops the run and is reported.
