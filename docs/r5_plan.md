# Architect plan - R5 production readiness (intent #209)

I read seq 209: P2 remediation closed on the Reviewer's APPROVE; proceed with R5. The plan below stays inside the approved v7 architecture.

## 1. Design impact: none
R5 is the remaining part of the already-approved v7 scope (its deployment section names the ingress service and withholds the public URL). No new operations, capabilities, signals or gates are introduced: the service invokes the existing `approval.decide` command and reuses the existing escalation worker. **No v8 baseline is warranted.**

## 2. Service architecture (application-owned)

```
cmd/slack-ingress/main.go            # root module, no framework change
  config (validated at startup, fail closed):
    SLACK_SIGNING_SECRET             # deployment boundary, required, never logged
    SLACK_BOT_GATEWAY_URL            # from gateway discovery
    POC_DB_DSN_FILE                  # PostgreSQL DSN file, never printed
    POC_TEAM_ID, POC_CHANNEL_ID      # required
    POC_PRINCIPALS, POC_APPROVERS    # explicit identity and permission tables
  compose: pool -> River runner (flows/resumes/default) -> execb host ->
           durable runtime -> miniapp app -> ingress handler on :8080
  periodic: escalation recovery sweep (River periodic job)
  lifecycle: SIGTERM -> http.Server.Shutdown -> runner.Stop -> pool.Close
```

Exposure: a Sprite service with `--http-port 8080`. The URL stays private until you authorize publication.

## 3. Durable escalation operations

| Concern | Design |
|---|---|
| Retry limits | `attempts` in `approval_escalations`; at `MaxEscalationAttempts` (8) the row becomes `state='dead'` with the last error recorded - no infinite retry |
| Lease recovery | existing `RecoverPendingEscalations` wired as a periodic River job (the R5 requirement that a retryable row has a process that retries it) |
| Dead-letter | `state='dead'` rows are the durable record; an operator listing (`Escalations(ctx)`) surfaces them; nothing is silently dropped |
| Concurrency | the lease claim already serializes; tested |
| Shutdown | in-flight post finishes or releases its lease; restart re-claims expired leases |

## 4. Tests (real PostgreSQL, failure, concurrency, security)

1. Startup validation: missing secret, team, principals or DSN refuses to start.
2. Signed request through the real service mux applies the decision once (existing engine test extended to the service wiring).
3. Escalation retry limit: repeated post failure ends in `dead` with attempts recorded.
4. Lease recovery after a simulated crash (expired lease + sweep) posts exactly once.
5. Concurrency: two sweep workers post once.
6. Graceful shutdown/restart: cancel mid-run, restart, pending escalation recovers.
7. Security: no signing secret, token or DSN in logs or evidence (redaction test).

## 5. Gates and evidence
The same 13 v7 gates: 12 applicable pass, `live:click` stays NOT RUN until you authorize URL publication, secret delivery, Slack configuration and the click. Fresh evidence artifact with commit, digests, provenance, configuration digest and per-gate output. Independent Reviewer assessment requested after the run.

## 6. Owner inputs needed (later, not for coding)
- How the signing secret reaches the deployment boundary (Fly secret versus environment file).
- Where the principals/approvers configuration lives.
- Sprite service name/port confirmation and, at the end, live authorization.

## 7. What I need now
Confirm this plan. Then switch me out of Plan mode so the implementer can build R5 and run the gates; the live click remains withheld until your explicit authorization.
