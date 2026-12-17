# R5 implementation plan

Intent: seq 210 (`ent_cd1c5dbddc5233b1b7531cd6`) - R5 production readiness approved.
Governing design: `miniapp.design/v1` v7 (`art_5c7816528e8cee97edebb509`,
digest `5de727e7…ac90b`). No v8 baseline: R5 stays inside the approved v7 scope.

## 1. Goal

Turn the tested ingress handler and escalation mechanics into a production-wired,
recoverable service: runnable ingress, secure configuration, River lifecycle,
durable escalation recovery with retry limits and dead-letter, graceful shutdown,
and real-database failure/concurrency/security tests - without expanding the
Miniapp Studio framework.

## 2. Guardrail mapping (mandatory)

| Guardrail | Implementation |
|---|---|
| 1. Production-safe bootstrap | `New()` (tests) keeps truncation and fixtures; `NewService()` runs migrations and non-destructive DDL only - never truncates, seeds or drops. A test proves a pre-existing row survives `NewService`. |
| 2. Durable recovery | Lease-guarded claims, periodic River sweep, `MaxEscalationAttempts = 8` then `state='dead'`, concurrency serialized by the lease. At-least-once only; no external exactly-once claim. |
| 3. Security | Fail closed on missing configuration; signing secret from the deployment boundary only; redacted `String()`; no default principals or approvers; logs scanned by a test. |
| 4. Lifecycle | SIGTERM/SIGINT -> HTTP `Shutdown` -> River runner `Stop` (drain) -> pool `Close`; restart recovery test; Sprite-native service, no systemd or root install. |
| 5. Verification | PostgreSQL failure, concurrency, retry, shutdown and security tests; 12 applicable v7 gates; fresh evidence; independent review. |

## 3. Structure

```
cmd/slack-ingress/main.go     # flags/env, signal handling, HTTP server (:8080), /slack/interactions, /healthz, /readyz
host/config.go                # ServiceConfigFromEnv: validation, redacted String()
host/service.go               # NewService: production composition (no truncation/fixtures)
host/escalation.go            # MaxEscalationAttempts, dead-letter, Escalations listing, sweep wiring
host/service_test.go          # guardrail tests
host/engine_test.go           # existing engine suite; R5 recovery/retry tests appended
docs/r5_plan.md               # approved plan (digest 032e4400…8466)
```

No new Miniapp module, no new operations, no framework change.

## 4. Work packages

### W1 - configuration (`host/config.go`)
- `ServiceConfig{DSN, SigningSecret, TeamID, ChannelID, BotGatewayURL, Principals map[string]string, Approvers []string, Addr}`.
- `ServiceConfigFromEnv()` requires every field (DSN from `POC_DB_DSN_FILE`), parses `POC_PRINCIPALS` (`{"U…":"principal"}`) and `POC_APPROVERS` (comma list), rejects empty sets, and never defaults a principal or approver.
- `String()` prints counts and non-secret fields only; the signing secret and DSN are always `<redacted>`.

### W2 - production composition (`host/service.go`)
- Extract the composition body into `compose(ctx, dsn, slackGatewayURL, opts)` with `opts{truncate bool; approvers []string; principals map[string]string}`.
- `New()` = `compose(..., truncate: true, test principals/approvers)` - unchanged behavior for the existing suite.
- `NewService(ctx, sc)` = `compose(..., truncate: false, sc.Approvers, sc.Principals)`: migrations plus `CREATE TABLE IF NOT EXISTS` only.
- Delivery grants: one `approval.decide` grant per configured approver; `approval.request` for the requester. Static policy subjects derive from the same configuration.

### W3 - escalation operations (`host/escalation.go`)
- Move `MaxEscalationAttempts = 8`, the claim/post/release logic and the retry worker.
- On claim, `attempts` increments; when `attempts >= 8` and the post fails again, set `state='dead'` with `last_error` recorded instead of releasing.
- `Escalations(ctx)` lists pending/posted/dead rows for the operator.
- Periodic sweep: `river.PeriodicJob` every minute calling `RecoverPendingEscalations`, registered on the service runner.
- Guarantee documented: at-least-once; duplicates possible after an ambiguous provider acknowledgement.

### W4 - service (`cmd/slack-ingress/main.go`)
- Build `ServiceConfigFromEnv`, then `NewService`, then an `http.Server` with the ingress handler, `/healthz` (200) and `/readyz` (DB ping).
- Handle SIGTERM/SIGINT: `Shutdown` with a bounded context, then runner stop, then pool close.
- Refuse to start on any configuration error; log the redacted config once.
- Sprite-native: a supervised service with `--http-port 8080`; no systemd, no root.

### W5 - tests (`host/service_test.go`, `host/engine_test.go`)
1. `TestServiceConfigFailsClosed` - each required field missing is an error; no defaults.
2. `TestServiceConfigRedacts` - secret and DSN never appear in `String()`.
3. `TestNewServiceKeepsExistingData` - a seeded row survives `NewService` (contrast with `New`).
4. `TestServiceSignedRequestApplies` - signed interaction through the service mux (real PostgreSQL) applies once.
5. `TestEscalationDeadLetter` - eight failed posts end in `state='dead'`, attempts 8, nothing posted.
6. `TestEscalationSweepRecoversLease` - expired lease + sweep posts exactly once.
7. `TestEscalationConcurrentClaims` - two workers, one post.
8. `TestGracefulShutdownAndRestart` - cancel mid-run, assert clean stop, restart, recover.
9. `TestNoSecretsInLogs` - captured logs contain no secret or DSN.
10. `TestApprovedR5PlanDigest` - `docs/r5_plan.md` still hashes to `032e4400…8466`.
11. `TestApprovedR5ImplementationPlanDigest` - this document's approved digest (filled after approval).

## 5. Verification
- Both modules: build and offline tests.
- Engine suite on a fresh Docker PostgreSQL 18 database.
- The 12 applicable v7 gates (`live:click` stays NOT RUN until Owner authorization of URL, secret delivery, Slack configuration and the click).
- Fresh evidence artifact: commit, design/plan digests, both plan digests, provenance, config digest, reference digests, per-gate output.

## 6. Sequence
1. This plan's digest is approved.
2. Implementer commits W1-W5, records the commit, re-runs the gates, records the lifecycle.
3. Independent Reviewer assessment.
4. Only then: Owner decision on public URL, signing secret, Slack Request URL and live click.

## 7. Non-goals
- No framework expansion; no new Miniapp capabilities.
- No public URL publication, secret delivery, Slack configuration, deployment or live click in this increment.
