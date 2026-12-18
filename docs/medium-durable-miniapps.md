# Durable Business Applications with Miniapp Studio API v3

*A reference for developers and operators.*

An approval looks like a function call and behaves like a small workflow. Someone
requests a decision, a human takes minutes or hours to make it, the process may restart
in between, and the final state change must happen exactly once. Most Go services
reimplement that workflow before they write a line of business code: a queue, a state
table, retry logic, a lock around the final update, and an operator runbook for when the
queue backs up.

Miniapp Studio API v3 reverses the default. The Miniapp *declares* its business
operations and their consequences; the framework owns delivery, durability,
authorization, retries, reconciliation and recovery. This reference explains that
division using the Slack Approvals POC - a durable, human-in-the-loop approval driven
from Slack - and the framework's actual API v3 surface. It is written for two readers:
the developer deciding what to declare, and the operator deciding what to run, watch and
recover.

## Contents

1. The mental model
2. The API v3 surface
3. Execution classes A-D
4. The approval lifecycle end to end
5. Delivery and resume
6. Effects: declarations, outcomes, retries
7. Identity, roles and authorization
8. Credential custody
9. Operations reference
10. Testing and verification
11. Anti-patterns and lessons learned
12. The growth gate
13. Conclusion

## 1. The mental model

Three layers, with sharp responsibilities:

- **The Miniapp** declares business meaning: operations, permissions, logical keys,
  provider capabilities, effect sites, signals and approvals. It is pure Go plus the
  `sdk` package.
- **The engine** (the `runtime` module) executes those declarations: transactions,
  durable steps, effect journaling, signal delivery, retries, leases, fencing.
- **The host** wires the engine to a deployment: database pool, River client, connector
  transports, workers, HTTP ingress, configuration and lifecycle.

The Miniapp never opens a queue, never holds a provider credential, and never decides
when to retry. The host never implements business rules. A useful test for where code
belongs: if it would still be true for a different provider or a different company, it
is likely framework or host; if it names the business decision, it is Miniapp.

## 2. The API v3 surface

A Miniapp starts with one shell:

```go
var App = sdk.New("slack-approvals")
```

Operations are registered with `Query`, `Command`, `Job`, `Batch` and `Flow`. Every
registration takes a `Spec`:

```go
type Spec[I any] struct {
	Permission string            // required to invoke (non-empty)
	LogicalKey func(I) string    // business sameness for retries/redrives
	KeyedBy    func(I) Aggregate // optional aggregate membership
	Uses       []CapabilityRef   // provider capabilities (async only)
	Version    int              // async compatibility (positive for async)
}
```

The SDK validates at registration time and panics on violations - a missing
permission, a non-positive async version, `Unkeyed()` on a non-Query, or a Class A
operation that declares provider capabilities. That last rule is structural: provider
work starts at Class B.

A read-only `Query` may be `Unkeyed()`; every other operation needs a `LogicalKey`.
The key is the identity of the business operation: retries and duplicate submissions with
the same key converge on one execution, and the same key with different input is
refused as a conflict rather than silently re-executed.

Provider access is typed, never a raw HTTP client. Reads are `ReadCapability`:

```go
type ReadCapability[Request, Response any] interface {
	Ref() CapabilityRef
	Read(ctx any, conn Connection, req Request) (Response, error)
}
```

and mutations are `Capability`:

```go
type Capability[Request, Response any] interface {
	Ref() CapabilityRef
	Call(ctx any, conn Connection, req Request, id EffectID) (Response, error)
	Reconcile(ctx any, conn Connection, req Request, id EffectID) (Response, Outcome, error)
	Classify(err error) Outcome
}
```

`Connection` is the framework-owned provider transport. The adapter makes requests
through it; it does not construct its own HTTP client, and the Miniapp never sees a
credential.

Inside handlers, the verbs are explicit:

- `Load`/`LoadAs` - a recorded read at a stable site, optionally a capability read.
- `Tx`/`TxAs` - one atomic business transaction with a recorded result.
- `Effect` - one journaled provider mutation at a stable site.
- `TxApproval`/`TxApprovalAs` - apply an accepted approval decision atomically.
- `Wait`/`WaitAs` - park a Flow until a signal arrives.
- `Sleep` - a durable timer (Flow only).
- `Deliver`/`DeliverEvent` - deliver a signal from a Writer (Command or Flow Tx).
- `Start` - durably start an async operation from a synchronous Command.

### Deriving the contract

Operations are declarative, so the contract is derived, not written. The manifest
(`miniapp.json`) declares the Miniapp id, the owner, the workflows (class, files,
substrate, database, role, target, isolation), the allowed modules and the derived
contract. `studio contract check` compares the declared contract with what the source
actually registers and reports `MATCH` or `MISMATCH`; `--emit-derived` prints the exact
block to paste deliberately after a real change.

The extractor reads the **registered handler literal**: operations, permissions,
logical-key fingerprints, versions, `Uses`, and sites for `Load`, `Effect`, `Tx`,
`Wait`, `Sleep` and `Start`. It does not derive `LoadAs` or `WaitAs` sites - a detail
that shapes handler design (if a site must appear in the contract, use the base verb).

Admission then checks the things a compiler cannot: that imports stay inside the
Miniapp allow-list, that each workflow's files are bound to the class they declare and
carry the expected runner evidence, that role/target combinations are authorized, that
the database substrate is supported, that Class D workflows name crash tests, and that
connector descriptors are complete. A contract mismatch on a pristine copy is a
framework defect, never something to hand-edit away.

Sites are stable literal names. The runtime uses them to replay a handler deterministically
after a crash: a replayed `Effect` returns its recorded result instead of calling the
provider again, which is why handlers must treat verb results as recorded-or-fresh JSON
and why dynamic site names are refused.

## 3. Execution classes A-D

The class is a property of an **operation**, not of a Miniapp. One Miniapp may register
Class A commands, a Class B job, and a Class D flow.

| | A - ordinary operation | B - simple background job | C - bounded multi-step | D - durable business workflow |
|---|---|---|---|---|
| Shape | one request, no lifecycle | one independently retryable operation | resumable batch with a cursor | long waits, signals, checkpointed resume |
| Substrate | Go handler + PostgreSQL transaction | River | River (or DBOS by approved exception) | PostgreSQL-native (or DBOS by approved exception) |
| Provider access | **none** | `Effect`, `Load` | item verbs | run verbs |
| Failure contract | caller retries the request; idempotency key protects writes | retry from scratch with a stable key | per-record identity, durable cursor | replay and fencing |
| Required tests | unit, contract, authorization probes, idempotency replay | enqueue atomicity, retry, terminal failure, duplicate collapse | per-record resume, partial-failure policy | checkpoint recovery, fencing, no repeated confirmed effects |
| Typical use | validate input, read a record, create one record, start a workflow | send one notification, process one webhook, sync one record | import or reconcile many records | approvals, multi-stage business processes |

**Use the lowest class that satisfies the failure contract.** A higher class is not
"safer"; it adds a database, a worker, a queue and a runbook.

**The POC's classification** (verified against `miniapp.json` and the registrations):

| Operation / component | Class | API v3 machinery |
|---|---|---|
| `approval.start` | **A** | `Command` + `Start` |
| `approval.decide` | **A** | `Command` + `DeliverEvent` |
| The approval itself | **D** | `Flow` + `Wait` + `TxApproval` + `Effect`s |
| Slack card and final status | D context | `Effect` inside the Flow |
| Escalation recovery | host-owned | River infrastructure - **not** a registered Class B Miniapp operation |
| Approval status read | host/operator | direct read in the operator binary - **not** a registered API v3 `Query` |
| Batch approval processing | **C** | **not implemented** |

The central lesson: **an approval click is not itself a durable workflow.** The Class A
Command delivers the decision transactionally; the Class D Flow owns waiting, resumption,
revision validation and business outcome application.

Execution classes belong to individual registered operations, never to the whole Miniapp.

## 4. The approval lifecycle end to end

The POC implements a human approval over Slack. The Miniapp declares an approval signal:

```go
var ApprovalSignal = sdk.Approval[FlowInput, string, SubjectView]("approval.decision",
	sdk.RequirePermission("approval.decide"),
	sdk.Expires(ApprovalExpiry),
	sdk.Authorize(AuthorizeDecision),
	sdk.BindTo(BindApprovalSubject),
)
```

Four concerns in one declaration:

- **Permission** - the capability required to decide.
- **Expiry** - a business deadline (an explicit `NoExpiry()` is the alternative; absence is refused).
- **Authorize** - a pure policy function run at delivery with the acting principal and the decision. In the POC it checks that the principal is on that approval's approver allowlist. A mapped Slack identity is an identity, never a permission.
- **BindTo** - resolves the subject: its identity, revision, view and the database lock coordinates. The engine records the binding when the approval is first shown.

The lifecycle then runs as follows.

1. **Start (Class A Command).** One Writer transaction calls `Start` for the Flow and inserts the correlation row (`approval_id`, execution reference, subject revision and digest). Both commit or neither does. The correlation row is an index for display and authorization - the Flow is the source of truth, never the row.
2. **Card (Effect).** The Flow posts a Block Kit card through a Slack capability. Button values carry only the opaque `approval_id`: no execution reference, no tenant, no signal name.
3. **Wait (Class D).** The Flow parks. Nothing is held in memory; the wait is a row in PostgreSQL with a deadline.
4. **Deliver (Class A Command).** An inbound decision resolves `approval_id`, locks the correlation row, refuses stale revisions or non-pending state, inserts a delivery-dedupe record, and calls `DeliverEvent` - all in the same transaction.
5. **Apply (TxApproval).** The engine revalidates the accepted subject revision under row lock *before* the callback body runs; a drifted revision voids the approval. The callback performs the business update and bumps the revision.
6. **Final (Effect).** The Flow posts the outcome.

The `Wait -> TxApproval` core looks like this (condensed from `miniapp/flow.go`):

```go
raw, err := sdk.Wait(ctx, "await-decision", sdk.Signal[string]{Name: "approval.decision"})
if err != nil {
	return "", err
}
parts := strings.Split(strings.ReplaceAll(string(raw.([]byte)), "\"", ""), "|")
decision := parts[len(parts)-1]
state, err := sdk.TxApprovalAs(ctx, "apply-decision", "approval.decision", func(w sdk.Writer) (string, error) {
	newState := map[string]string{"approve": "approved", "reject": "rejected", "request_changes": "changes_requested"}[decision]
	_, err := w.DB().Exec(w.Context(),
		`UPDATE approval_requests SET state = $2, subject_revision = subject_revision + 1, updated_at = now()
WHERE approval_id = $1 AND state = 'pending' AND $2 <> ''`, in.ApprovalID, newState)
	if err != nil {
		return "", err
	}
	return newState, nil
})
```

The `UPDATE` guard is defense in depth. The guarantee is the engine's lock-and-compare
around the accepted decision.

## 4.1 The Flow authoring subset

Flows are translated and verified before they run, against a deliberately small subset:

- Straight-line statements plus exactly `if err != nil { return ... }`. No `for`,
  `range`, `switch`, `select`, `goto`, labels, `go` or `defer`.
- Verbs are recognized only in the **registered literal**, with literal site names;
  a helper hides the verb from the extractor.
- Capability and signal references must resolve to literals in the same file, and a
  signal must be declared in the file that registers the Flow.
- Handlers may not read package variables, may not read the database inside `Load`,
  and may chain at most one method level on the verb-fn handle
  (`w.DB().Exec`, `w.DB().QueryRow`).
- `WaitAs` is runtime-only: the translator accepts `Wait`, so the decided value is
  consumed as a validated string.

The practical consequences: put start-time data in the operation input instead of
re-reading it; keep decisions in a wire format the authorizer validates; keep every
verb visible in the registration; and run the translator early - a runtime API existing
does not make it expressible in a Flow.

## 5. Delivery and resume

Signal delivery goes through the Writer, which means it composes with the business
transaction:

- `DeliverEvent(w, execRef, site, signal, eventID, value)` requires a stable event ID. The POC derives it from the Slack user, the approval and the interaction timestamp - never the button's `action_id`, which identifies a button rather than a click.
- Delivery validates the signal's permission, runs its authorizer, checks the one-shot identity and writes the signal row; the Flow resume is enqueued in the same transaction. There is no lost-wakeup window and no "delivered but not queued" state.
- Duplicate deliveries converge: the same event ID is deduplicated, and a second accepted decision cannot re-apply because the revision has moved.

The River topology matters to operators: Flow starts ride one queue and durable resumes another, and resume delivery runs through a tenant-fenced River client. A worker that is not configured for those queues will leave jobs unclaimed - the symptom is a job sitting `available` with attempt zero.

## 6. Effects: declarations, outcomes, retries

Every mutating capability carries a `CapabilityDeclaration`: a kind (`CapabilityReadOnly` or `CapabilityMutatingEffect`), request/response schema ids, optional limits, and a provider idempotency declaration.

| Provider behavior | Declaration | Retention | Ambiguity handling |
|---|---|---|---|
| honors the effect id | `ProviderHonorsEffectID` + scope | finite window or never expires | provider deduplicates |
| no idempotency key | `NoProviderIdempotency` | not applicable | `Reconcile` must resolve from evidence |
| read-only | `IdempotencyNotApplicable` | not applicable | not applicable |

The outcome protocol is three-valued:

- `Call` returns an error, and `Classify` maps it: `NotApplied` only with proof the provider did not act (a definitive 4xx, including rate limiting); `Unknown` for timeouts, 5xx and unreadable responses.
- On `Unknown`, the engine runs `Reconcile`, which must answer from provider evidence: `Applied` when the exact record is found, `NotApplied` only when the evidence is complete, `Unknown` otherwise. A truncated evidence page is never "not applied" - that would turn an unknown into a double send.
- Retries, leases and fencing are the engine's. Handlers do not sleep-and-resend.

Two guarantees follow, and they are different:

- **External delivery is at-least-once.** A provider that accepted a message whose acknowledgement was lost can receive it again.
- **Internal application of the business decision is exactly-once**, protected by revision fencing and idempotent records.

Never claim external exactly-once without a proven provider-side idempotency mechanism.

## 7. Identity, roles and authorization

Two application roles:

- **Role 2a** - the bounded agent/runtime layer. It reasons and proposes; it has no database or business-effect authority. It runs in a Sprite.
- **Role 2b** - the deterministic Core/execution layer. It owns durable truth and effect authorization. It runs on a Machine, or as an isolated Sprite task.

The dependency direction is one-way: 2a proposes through declared operations, 2b executes. A shared rule lives in 2b only.

How they cooperate: 2a turns ambiguous input into a typed, proposed request; the framework
validates and hands it to 2b; 2b performs exactly one deterministic operation - a
transaction, a capability call, a journal entry, an outcome - and returns the outcome as
data. 2a may continue the conversation with that data, but it can never "fix" a durable
decision by writing around 2b. The UI/edge role is non-authoritative ingress and
presentation, and the framework itself is not a numbered role and never sits in the
authority chain.

Authorization is layered, and each layer answers a different question:

1. **Ingress policy** - may this principal invoke this operation at all? (Static policy at the command boundary.)
2. **Effect grants** - may this execution perform this capability for this operation? (Grant store at delivery/effect time.)
3. **Per-approval allowlist** - may this principal decide *this* approval? (The approval authorizer, revalidated when applied.)

`approval_id` travels through all three as correlation, never as authority. A caller who possesses it gains nothing; the principal is checked independently.

## 8. Credential custody

Provider credentials live at the connector boundary: a Fly Sprites connector (or Custom Connector) holds the token, and the gateway injects it per request. The workload receives a scoped capability reference, never a token.

`fx.Conn` makes the boundary structural rather than conventional:

- the origin is pinned at construction; request paths must be relative and stay under it;
- redirects are rejected;
- request and response bodies are bounded;
- caller headers that carry credential material (`Authorization`, `Cookie`, `X-Api-Key`, ...) are refused.

The only auth header the transport can set is the framework's internal credential carrier, populated after grant evaluation and mint. In the POC the gateway performs the injection, so the transport is deliberately unauthenticated: the app never holds the Slack token.

Inbound credentials are separate. Slack signs interactive requests with the app's signing secret; that secret is delivered at the deployment boundary as a protected file (0600, 0700 parent), read by the service, compared in constant time over the raw body with a timestamp window, and never logged. The public URL is never treated as authentication.

## 9. Operations reference

**Topology.** A Miniapp-backed service runs in a Sprite as a supervised service on an HTTP port, with the URL optionally published. The durable database is PostgreSQL 18 (the POC uses a direct, non-pooled Neon endpoint with SSL). The connector gateway provides provider credentials.

**Configuration is fail-closed.** The service refuses to start when the signing secret, team identity, channel, principals, approvers, database DSN or gateway URL is missing. Protected files are verified by permission and readability - their contents are never printed. The configuration renderer redacts secrets and DSNs.

A configuration reference (names and meaning; values are secrets or deployment data):

| Variable | Meaning | Required |
|---|---|---|
| `POC_DB_DSN_FILE` | file holding the PostgreSQL DSN | yes |
| `SLACK_SIGNING_SECRET_FILE` | protected file (0600) with the Slack signing secret | yes (inline form is test-only) |
| `POC_TEAM_ID` | the one accepted Slack workspace | yes |
| `POC_CHANNEL_ID` | the one allowed Slack channel | yes |
| `SLACK_BOT_GATEWAY_URL` | connector gateway base, discovered at run time | yes |
| `POC_PRINCIPALS` | JSON object mapping Slack user id to principal | yes |
| `POC_APPROVERS` | principals allowed to decide | yes |
| `POC_ADDR` | listen address | default `:8080` |
| `POC_MAX_CONNS` | bounded connection pool | default 8 |

**Health and readiness.** Liveness is process health; readiness is a database ping. Both are exercised through the public URL during acceptance. A service that is up but not ready must not receive traffic.

**Workers and queues.** Flow starts, durable resumes and escalation retries each ride queues; a missing queue shows as unclaimed jobs. The worker client is tenant-fenced.

**Retries and dead-letter.** The host-owned escalation delivery uses a lease-guarded pending row, an attempt counter, a durable retry worker and a terminal dead-letter state with the last error recorded. At-least-once is the guarantee; the dead-letter row is the audit trail for a delivery that exhausted its attempts.

**Recovery.** Expired leases are re-claimable by the periodic sweep. A restart does not lose pending work: the row survives and the sweep re-enqueues it. Recovery is tested, not assumed.

**Rollback.** Stop the service and restore URL authentication; the durable state remains consistent because every turn is transactional.

**Triage.**

| Symptom | Likely cause | Action |
|---|---|---|
| job `available`, attempt 0 | no worker for that queue | check the flow/resume/default queues are configured |
| job snoozed repeatedly | live lease or version hold | inspect state, wait past the lease; never bypass |
| escalation `dead` | retry limit reached | read the recorded error, fix the provider, re-queue via the operator |
| `/readyz` 503 | database unreachable | check the DSN file and connectivity |
| ingress 401 | bad signature, wrong secret or stale timestamp | check the secret file and the clock |
| ingress 200 but nothing happened | unknown Slack user or disallowed channel | check the principals and channel configuration |
| approval pending after a click | Request URL missing or delivery rejected | inspect delivery rows and the service log |

**Migrations** are numbered, embedded and immutable once applied. Production bootstrap runs migrations and non-destructive DDL only - never the test truncation or fixtures.

**Observability.** The effect journal and durable step records answer "what happened" without application logging. Logs carry ids, timestamps and outcomes, never bodies or credentials.

## 10. Testing and verification

Three lanes, each with a different claim:

1. **Offline unit tests** drive handlers with stub hooks: site order, capability per site, payloads, expected denials, identity mismatches. Stub hooks are for offline tests only.
2. **Engine integration tests** compose the real runtime over a disposable PostgreSQL 18: real River worker, real effect journal, a loopback provider double. They prove exactly-once application, duplicate convergence, retry and dead-letter, restart recovery and the acknowledgement budget.
3. **Live tests** run inside the authorized environment against the real connector gateway: identities, permissions, channel access, reads, posts with authorship read-back, and negative cases (missing scope, unjoined channel, token-type restriction).

Then the gates:

| Gate | Proves |
|---|---|
| `go:build` | both modules compile |
| `go:test` | the offline unit lane |
| `miniapp:build` / `miniapp:test` | the admitted module compiles and tests alone |
| `test:integration` | the real engine over PostgreSQL 18 |
| `signature:table` | the raw-body verification matrix |
| `ack:latency` | the three-second budget on the real path |
| `contract:check` | declared contract equals derived |
| `admit` | the framework boundary rules |
| `sdk:vendor` | reproducible dependencies |
| `security:secrets` | no credential material |
| `refs:untouched` | reference repositories unchanged |
| `live:click` | the Owner-authorized live interaction |

 Each gate has an exact command and environment; evidence is an artifact, and an independent reviewer reproduces the gates before acceptance. A green offline suite never implies a live lane passed.

## 11. Anti-patterns and lessons learned

- **Provider calls in Class A.** The SDK refuses `Uses` on Query/Command; split into a Class A trigger plus a Class B job.
- **Type-asserting a verb result.** Replayed effect results return as recorded JSON; decode instead.
- **One module for Miniapp and host.** A Miniapp may import only `sdk`, `spec` and the pinned kernel handler allow-list; the executor host belongs in its own module.
- **A manifest class the code does not implement.** Admission requires the runner evidence (minirun tick, River markers) in workflow files.
- **Hand-editing the derived contract.** Derive, paste deliberately, and never edit to make a mismatch disappear.
- **A stale vendor copy.** `go mod vendor` snapshots replaced local modules; re-vendor after changing one.
- **Over-constraining provider metadata.** Assert the identity field that matters, not every field.
- **A finite framework rate limit on a shared scope.** Finite limits hold rather than wait, so a shared scope can starve later effects; handle provider 429 in `Classify` instead.
- **Assuming a runtime API is expressible.** The Flow translator has a narrower subset than the runtime (for example `WaitAs` is runtime-only); run the translator early.
- **A committed dedupe row with no delivery.** Dedupe and delivery must share one transaction, and a pending delivery needs a retry driver.
- **A different Spec at bind time.** Registration and the host binding must use the same literal; the runtime refuses a mismatched version or permission.
- **A resume queue with no worker.** Flows park correctly and then never move; the job sits unclaimed.
- **Treating a mapped identity as permission.** The principal still has to pass the per-approval authorize step when the decision is applied.
- **An operator harness without a confirm flag or channel allowlist.** Creation must be explicit and confined to the channel the ingress serves; a unique subject index is the race backstop for convergence.
- **Acknowledging before the delivery commits.** Verify first, then commit, then answer the provider; a failed durable delivery must never be answered with success.

## 12. The growth gate

When the framework genuinely lacks a capability: identify it precisely, demonstrate why existing API v3 primitives cannot satisfy it, record reproducible evidence, evaluate compatibility, security and alternatives, and submit it through the framework growth gate for Owner review. Do not recreate framework infrastructure inside the Miniapp, and do not modify the framework in a project. A framework enhancement happens only after the growth gate and separate authorization.

## 13. Conclusion

Durable business applications should treat correctness and recovery as framework responsibilities, not application-level afterthoughts. The Miniapp declares the decision and its consequences; the framework owns the waiting, the journal, the retry, the fence and the recovery. If your handler has to remember what it was doing after a crash, you are building a workflow engine whether you planned to or not.

Declare the decision, bind it to its subject, and let the engine own the waiting.
