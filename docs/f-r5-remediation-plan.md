# F-R5 remediation implementation plan

Intent: seq 227 (`ent_517c17432bac889726f9d519`) - R5 review disposition, APPROVED WITH
REMEDIATIONS. Governing design: `miniapp.design/v1` v7 (`art_5c7816528e8cee97edebb509`,
digest `5de727e7…ac90b`). No v8 baseline: this is a bounded remediation of verification
evidence and testability, not an architecture change.

## 1. Scope

- **F-R5-1**: extract the production mux builder and test the production wiring surface.
- **F-R5-2**: regenerate evidence with the complete integration-test results and
  individual test verdicts.
- **O1**: an explicit Owner decision on production approval creation - planned here,
  **not implemented** in this increment.
- Re-run all 12 applicable v7 gates, fresh evidence, independent Reviewer delta
  confirmation.

## 2. F-R5-1 - production mux builder and tests

### Refactor
Move mux construction out of `cmd/slack-ingress/main.go` into the host package:

```go
// host/service.go
func (e *Engine) ServiceHandler(sc ServiceConfig) http.Handler
```

It builds `/slack/interactions` (ingress handler with `Revision: e.CurrentRevision`,
`Decide: e.RunDecide`, the configured team/channel/principals), `/healthz` and
`/readyz` (`e.Ping`). `cmd/slack-ingress` only calls it.

Extract the shutdown ordering into a testable function:

```go
// host/service.go
func shutdown(ctx context.Context, srv interface{ Shutdown(context.Context) error }, drain func() error, closeDB func())
```

The command passes the real server, `runner.Stop`, `pool.Close`; the test passes fakes
that record the order.

### Tests (host/service_test.go, integration where a DB is required)
1. `TestServiceMuxSignedRequest` - `NewService` + signed interaction through the real mux applies once (real PostgreSQL).
2. `TestCurrentRevisionAndPing` - revision read and Ping succeed while running.
3. `TestHealthzAndReadyz` - `/healthz` and `/readyz` return 200; `/readyz` returns 503 after the pool is closed.
4. `TestCapturedLogRedaction` - a slog buffer captures `LogConfig`; neither the signing secret nor the DSN appears.
5. `TestServiceConfigMissingDSN` - no `POC_DB_DSN_FILE` and no `TEST_DATABASE_URL` is an error.
6. `TestShutdownOrdering` - fakes record `http -> drain -> db` exactly.
7. `TestGracefulShutdownIdempotent` - `Close` twice is safe (kept from R5).

## 3. F-R5-2 - complete evidence

The next evidence artifact embeds the **complete** integration run, not a truncated
verdict list:

- the full `go test -tags integration ./host/ -v -count=1` output, or a generated
  verdict table with every test name and PASS/FAIL/SKIP (no `head` truncation);
- both module offline test verdicts with individual test names;
- commit, design/plan digests, both R5 plan digests, provenance commit, config schema,
  reference HEADs and tree digests;
- a header stating what is proven, mocked and NOT RUN.

## 4. O1 - production approval creation (Owner decision, not implemented here)

Options:
- **(a) Owner-controlled RunStart harness** (recommended): a small operator CLI in the approvals workspace that invokes the existing `approval.start` Class A command against the production database, with the requester principal granted by the Owner. No public endpoint, no new provider surface, same durable path.
- (b) An authenticated operator HTTP endpoint: expands the service scope; not recommended without a separate design.
- (c) Defer to a future Studio capability: requires the growth gate.

Recommendation: (a), as a separate increment with its own evidence and review.

## 5. Verification

- Both modules: build and offline tests.
- Engine suite on a fresh Docker PostgreSQL 18 database.
- The 12 applicable v7 gates (`live:click` stays NOT RUN).
- Fresh evidence artifact per §3.
- Independent Reviewer delta confirmation requested; no self-approval.

## 6. Boundaries preserved

No Miniapp Studio framework change, no v8 redesign, no API v3 contract change, no public
URL publication, no signing-secret delivery, no Slack configuration or live interaction,
no deployment authorization.
