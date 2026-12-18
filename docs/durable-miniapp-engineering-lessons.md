# Engineering Lessons for Building Durable Miniapps

## A technical synthesis of Miniapp Studio, Sidekick, and the Slack Approvals POC

**Purpose:** Capture the engineering principles, architectural decisions, implementation lessons, failure modes, and governance practices learned while building Miniapp Studio and using Sidekick to deliver and verify a durable business application.

**Scope:** This document covers the work and evidence discussed through the completion of the v7 Slack approval POC, including its P1/P2 implementation, R5 production-readiness work, remediation cycles, live acceptance, and the subsequent GitHub publication plan. It is a lessons-learned synthesis, not a replacement for the authoritative design, ADRs, approved plans, API contracts, tests, or Sidekick ledger.

**Evidence discipline:** Statements about what the POC demonstrated are identified as demonstrated results. Broader recommendations are presented as engineering principles or future guidance. A successful POC is not treated as proof of every production requirement or every future use case.

---

## 1. Executive summary

The most important lesson is that a durable business application is not merely a web server with a database and a few background jobs. It is a controlled system for turning business intent into authorized, recoverable, and auditable outcomes.

The Miniapp Studio and Sidekick work established two complementary systems:

- **Miniapp Studio** provides the application framework and runtime machinery: typed Go primitives, API contracts, authorization boundaries, durable workflows, transactional effects, persistence integration, admission checks, and execution on the chosen platform.
- **Sidekick** governs the engineering and change process: Owner intent, approved plans and designs, bounded implementation, role separation, independent review, verification evidence, and lifecycle records.

The combined model is:

> Sidekick governs how business software is changed and delivered. Miniapp Studio governs how the resulting business software executes safely and durably.

The Slack approvals POC was a useful proving ground because it crossed several difficult boundaries at once: an external interactive system, human identity, authorization, durable workflow suspension and resumption, transactional business state, asynchronous processing, retries, deployment secrets, and live operational verification.

The final v7 POC reached an independently reviewed **APPROVE** disposition. The implementation report recorded 13/13 gates passing, including live acceptance. The Reviewer independently reproduced the 12 non-live gates and corroborated live acceptance through the evidence artifact, Owner attestation, and read-only live health probes. The Reviewer did not itself send another live interaction. The final review also explicitly bounded the proof: live retry and live expiry were not independently triggered during the final interaction; their guarantees rested on prior tests and mechanism evidence. External Slack message delivery remains **at-least-once**, while internal decision application is protected as **exactly-once in effect** through transactional deduplication and revision fencing.

The durable engineering lessons are broader than Slack:

1. Make business outcomes explicit and transactional.
2. Put authorization at the layer that owns the business decision.
3. Model external delivery as unreliable and potentially ambiguous.
4. Separate durable state from process memory and scheduler timing.
5. Make retries idempotent, observable, and recoverable.
6. Keep infrastructure plumbing in the framework and domain decisions in the Miniapp.
7. Treat evidence, provenance, and independent review as product-quality engineering artifacts.
8. Make the safe path the easy path through typed APIs, static/admission checks, Skills, and Taskfile tasks.
9. Preserve strict human authority over irreversible or externally visible actions.
10. Sell customer outcomes, not the complexity of the underlying machinery.

## 2. The system model: two products, two responsibilities

### 2.1 Miniapp Studio: application construction and execution

Miniapp Studio is a framework for building business-process applications. It is not intended to become a Studio control plane, a hosted coding-agent environment, or a general-purpose agent orchestration service.

The framework's responsibility is to provide a developer-friendly, security-first application foundation. Its value comes from making correct application structure straightforward and unsafe structure difficult to express or admit.

The project direction established several important boundaries:

- Miniapps contain business-specific logic and application declarations.
- Business logic uses the approved Miniapp API v3 machinery.
- Framework/runtime components own lifecycle, persistence integration, durable execution, authorization machinery, and other reusable plumbing.
- External adapters translate provider-specific requests and responses into validated application intent.
- Platform deployment is an execution concern, not a reason to move domain logic into infrastructure code.

A useful design test is: **Would this capability remain useful if Slack were replaced by another provider?** If yes, it may belong in a reusable framework primitive, subject to the framework growth gate. If it only understands Slack request signatures, Slack payloads, Slack channel IDs, or Slack-specific retry semantics, it likely belongs in an application-owned adapter or host layer.

### 2.2 Sidekick: engineering governance and controlled autonomy

Sidekick provides the process that keeps autonomous implementation bounded by human intent.

Its core pattern is:

1. Owner states intent and boundaries.
2. Architect/Planner reconciles existing state and proposes a bounded plan.
3. Owner approves the design/plan digest and any explicit decisions.
4. Implementer executes only the approved scope.
5. Verification gates produce reproducible results and evidence.
6. A separate Reviewer inspects the implementation and evidence independently.
7. The lifecycle is closed only when the applicable acceptance criteria and governance records support completion.

Sidekick is not simply a task tracker. Its value is the connection between authority, scope, implementation, evidence, and final disposition.

### 2.3 Why separation matters

Combining these responsibilities into one system would blur important trust boundaries.

- The framework should not decide who is allowed to approve a business action merely because an agent has a tool or a connector.
- The coding agent should not be able to expand the approved implementation scope just because a new capability looks useful.
- The implementer should not self-certify the correctness of their own work.
- A successful build should not be treated as proof of live integration behavior.
- A deployed application should not imply that public exposure or a consequential business action has been authorized.

The two systems complement one another precisely because they have different responsibilities.

---

## 3. Durable application architecture

### 3.1 Model business intent, not just HTTP requests

A durable Miniapp should model a business process as explicit state transitions and business outcomes. HTTP handlers, Slack buttons, scheduled jobs, and operator tools are merely ways to initiate or advance that process.

For the approval POC, the meaningful business objects included:

- An approval request with a stable identity.
- A subject and subject revision.
- A defined set of authorized approvers.
- A pending/terminal decision state.
- A durable delivery identity for each inbound decision.
- A workflow that can wait, resume, apply the decision, and report the result.
- An escalation record for expiry handling.

This is stronger than storing a Slack message ID and treating button clicks as the source of truth. Slack is an interaction channel; it is not the system of record for the approval decision.

**Lesson:** Provider payloads should identify or carry a request to act. The application database and transactional domain logic decide whether that action is valid and what outcome it produces.

### 3.2 Keep external adapters thin

The inbound Slack adapter should do only what is needed at the boundary:

1. Bound and read the raw request body.
2. Verify the Slack request signature before trusting or parsing the payload.
3. Check timestamp freshness and request shape.
4. Validate team and channel restrictions.
5. Map the Slack user ID to an application principal.
6. Invoke the existing application command through the approved API.
7. Return an acknowledgement only after durable delivery has succeeded.

The adapter should not directly implement the business approval transition, bypass authorization, or write arbitrary application state.

The outbound adapter should similarly provide a narrowly scoped capability, such as posting an approval card or status message. It should not become the owner of approval state or authorization policy.

This separation permits the communication provider to change without rewriting the durable business process.

### 3.3 Identity is not permission

The POC reinforced a critical security distinction:

- **Identity mapping** answers: which application principal corresponds to this external user?
- **Permission** answers: is that principal allowed to perform this particular action on this particular approval?

A mapping from a Slack user to `owner` does not by itself grant universal approval authority. The application must still enforce the per-approval approver policy and revalidate state at the point of application.

An authorization test is meaningful only if it reaches the authorization layer it claims to test. The D2 review found a vacuous negative test: a user was rejected earlier by a framework permission check, so the per-approval allowlist had never been exercised. The correction granted the test principal the required lower-level delivery permission and asserted the specific authorizer error (`not an approver`) while excluding the earlier `permission denied` error.

**Lesson:** Security tests must prove the intended control actually executed, not merely that the overall request failed.

### 3.4 Use API contracts as the application boundary

The POC preserved the Miniapp API v3 contract fingerprint through successive Slack and production-readiness increments. This was important because it showed that the application-specific work could be delivered without silently changing the framework contract.

A stable typed API provides several benefits:

- Business logic depends on explicit commands, flows, waits, and effects rather than direct infrastructure handles.
- The framework can validate declarations and generated contracts.
- Admission checks can reject invalid structures before deployment.
- Coding agents have a small, documented surface to use.
- Implementations can be reviewed against a stable contract rather than a broad collection of helper functions.

The framework should make business intent expressible without exposing raw database access or provider-specific plumbing to every application.

### 3.5 Preserve role and dependency boundaries

The project established explicit separation between the bounded agent runtime (Role 2a) and deterministic/core application responsibilities (Role 2b). The essential lesson is not the role numbering itself, but the direction of authority and dependencies:

- Agent-facing code should use narrow, typed capabilities and application APIs.
- Agent processes should not acquire direct database handles or bypass Core authorization.
- Deterministic application and persistence logic should remain in the appropriate Core/framework boundary.
- Cross-boundary communication should be explicit, versioned, scoped, and authenticated.

The goal is to make inappropriate dependencies difficult to introduce and straightforward to detect in static checks and review.

---

## 4. Durable workflows and transactional business outcomes

### 4.1 A workflow is a persisted process, not a long-running goroutine

A workflow that waits for a human decision may remain suspended for minutes, hours, or days. It cannot depend on a process staying alive or on a goroutine retaining local variables.

The durable model is:

- Persist workflow state.
- Record the wait point and the information needed to resume.
- Persist the inbound event before acknowledging it.
- Resume through the durable runtime/worker mechanism.
- Revalidate the business state when applying the result.

The POC demonstrated durable Flow parking and resumption through the existing runtime and River-backed queues. Flow starts and resumes used distinct queues, and the fenced River runner was necessary for resume delivery. These details matter because a correctly stored event is not enough if the correct worker path does not consume it.

### 4.2 Keep the transaction after the wait

Human approval is inherently asynchronous. A workflow should not hold a database transaction open while waiting for a Slack click.

The safe shape is:

1. Start the approval and persist its correlation information.
2. Post the card.
3. Park at a durable wait.
4. Receive and persist a decision event.
5. Resume the workflow.
6. Execute the approval transition in a fresh transaction.
7. Post the resulting status.

The transaction that changes business state belongs after the wait, at the point when a validated decision is available.

This avoids long-lived locks and makes the process resilient to service restarts.

### 4.3 Revalidate at the point of effect

The POC used revision fencing and a second validation when applying the decision. This is essential because the world may change while a workflow waits.

A request that was pending when a card was posted may no longer be pending when a person clicks it. The subject may have changed revision, another approver may already have decided, or the request may have expired.

The apply transaction must therefore:

- Lock or otherwise serialize access to the relevant business row.
- Confirm the expected revision.
- Confirm that the request is still in an eligible state.
- Apply the state transition once.
- Increment the revision.
- Record the decision/outcome atomically.

Do not assume that validation performed when the card was rendered remains valid when the click arrives.

### 4.4 Use database constraints as correctness machinery

Application checks are necessary but not sufficient for concurrency correctness. Unique constraints and transaction isolation provide a final line of defense.

The POC used uniqueness and conflict handling for durable event deduplication and later introduced a unique subject index to protect approval-creation convergence.

A useful hierarchy is:

1. Validate input at the application boundary.
2. Check current state in the transaction.
3. Serialize conflicting mutations with row locking or equivalent concurrency control.
4. Enforce invariants with unique constraints.
5. Handle conflicts as expected business outcomes, not exceptional mysteries.

The unique index was important because a pre-check alone cannot prevent two concurrent creators from both observing that no row exists.

### 4.5 Separate the business outcome from message delivery

A Slack message is not the approval itself. The approval transition and the status notification have different durability properties.

The database transaction can guarantee that the internal decision is applied once. The external message provider may accept a post and lose the response, leaving the caller uncertain whether the message was delivered.

This distinction must be explicit in API semantics, documentation, monitoring, and customer promises.

---

## 5. Idempotency, retries, leases, and delivery guarantees

### 5.1 Exactly-once is a statement about a boundary

Avoid unqualified claims such as “the whole integration is exactly once.”

The POC established two different guarantees:

- **Internal decision application:** exactly-once in effect, through durable deduplication, transactional application, state validation, and revision fencing.
- **External Slack delivery:** at-least-once, with possible duplicate messages if Slack accepts a post but the acknowledgement is lost.

These guarantees are not contradictory. They describe different systems and different atomicity boundaries.

A database transaction cannot atomically commit with an unrelated Slack API call unless the provider offers a compatible idempotency protocol. In the general case, the application must choose a recoverable delivery strategy and document its ambiguity window.

### 5.2 Deduplication keys must encode the business identity

The inbound interaction event ID was corrected to include the Slack user ID, approval ID, and action timestamp. The approval ID was specifically required because omitting it did not reflect the full identity defined by the approved plan.

A useful idempotency key should:

- Be stable across retries of the same external interaction.
- Distinguish different users and different business requests.
- Be based on validated, canonical identifiers.
- Be persisted with the business operation.
- Be protected by a database uniqueness constraint.

Do not use a provider action name alone as an idempotency key. Do not rely only on in-memory caches.

### 5.3 Persist before acknowledging

The inbound HTTP handler must not return success before the decision has been durably accepted.

The POC's important behavior was:

- A successful durable delivery receives an acknowledgement.
- A failed durable delivery returns a non-success response rather than falsely claiming acceptance.
- If the process crashes after commit but before the HTTP acknowledgement, the external sender may retry; the durable deduplication path converges.

This is a general pattern for webhooks, event consumers, payment notifications, and other externally delivered commands.

### 5.4 Design retry state explicitly

The escalation review exposed a subtle but serious failure mode: a claim row was written before the Slack post, and if the post failed, future attempts saw the claim and skipped delivery forever. The system had a durable record of a claim but no recoverable delivery state.

The remediation introduced explicit pending/posted state and lease-guarded claims, plus durable retry scheduling and recovery.

A robust delivery state machine should define:

- Pending work.
- Who currently owns the lease.
- Lease expiry and reclaim conditions.
- Attempt count and last failure.
- Successful delivery state.
- Dead-letter state after a bounded number of attempts.
- Recovery behavior after process or worker failure.

Every state transition should be atomic and guarded against stale workers.

### 5.5 A lease needs fencing or a safe stale-worker rule

Leases prevent two workers from intentionally owning the same work simultaneously, but lease expiry can create an overlap: a slow old worker may still be executing after a new worker reclaims the item.

The system must ensure a stale worker cannot overwrite a newer claim or resurrect terminal state. Depending on the design, this can use a lease token/generation, conditional updates, ownership checks, or a proven state transition that makes stale writes harmless.

Tests should cover the lease-expiry boundary and stale worker completion, not only two workers racing on a fresh row.

### 5.6 Dead-lettering makes failure finite and visible

R5 introduced an eight-attempt bound and a durable `dead` state with a recorded last error. This avoids infinite retry loops and gives operators a queryable record of exhausted work.

A dead-letter mechanism is incomplete unless:

- The state persists across restarts.
- Terminal rows are not silently reclaimed.
- The last failure is recorded without leaking credentials.
- Operators can enumerate and diagnose dead items.
- Any replay/requeue operation is explicit and audited.

Dead-lettering is not the same as successful delivery. It means the system stopped automatic attempts and surfaced the unresolved outcome.

### 5.7 Recovery must have an actual driver

A retryable row alone is not a retry system. There must be a process that discovers pending or expired-lease work and schedules or executes recovery.

The POC wired recovery through River and a periodic sweep with a start tick. The production-readiness review specifically checked that recovery was connected to a real execution path.

General lesson:

> Every durable pending state must have an owner, a trigger, and a recovery path.

A design review should ask: if the process dies immediately after this row is committed, what exact mechanism causes the work to happen again?

---

## 6. External integration and Slack-specific lessons

### 6.1 Treat inbound and outbound integration as separate trust paths

The final POC used the user's own `miniapps` Slack app for both message posting and interactive callbacks.

The successful live arrangement was:

- Outbound Slack Web API calls went through the Fly Custom Connector `slack-miniapps`, which injected the bot credential.
- Inbound Slack interactive requests arrived at the dedicated `slack-ingress` Sprite and were verified using that app's signing secret stored at the Sprite boundary.
- The Miniapp authorization and durable decision path remained unchanged.

The identity investigation mattered. The workspace display name “Sprites Bot” did not prove that it was the same app as the developer dashboard's `miniapps` app. API verification showed distinct app and bot identities. The correct signing secret had to belong to the app that actually generated the interactive messages.

**Lesson:** Never select a signing secret based on a display name or channel name. Verify the app ID and bot identity.

### 6.2 Separate the bot token from the signing secret

These credentials have different purposes:

- The **Bot User OAuth Token** authorizes outbound Web API actions.
- The **Signing Secret** verifies inbound Slack requests.

The POC kept the outbound token in Fly's Custom Connector and the signing secret in a protected file on the Sprite. This reduced exposure of long-lived API credentials to application code and kept request verification at the ingress boundary.

Do not confuse either credential with a Slack Client Secret or app-level token.

### 6.3 Use a direct provider endpoint contract

The Fly Custom Connector used the Slack Web API base URL `https://slack.com/api`. The adapter's required methods were inventoried (`chat.postMessage`, `conversations.history`, and `auth.test`) and the associated bot scopes were assessed.

An outbound connector should be restricted to the smallest practical Sprite audience and API method set. A connector setting such as `allow_all=true` is a security decision, not a harmless default. Narrow access without unexpectedly breaking existing workloads; verify the actual authorized Sprite set after policy changes.

### 6.4 Socket Mode and HTTP Request URL are alternative ingress models

The miniapps Slack app initially had Socket Mode enabled. In that mode, Slack sends interactions over the WebSocket connection, so the HTTP Request URL field is not available or used in the expected way.

The POC selected HTTP ingress because the service already had a public HTTPS callback, HMAC verification, and a three-second acknowledgement contract. Socket Mode would have required a different transport design.

Do not enable both models casually or assume that configuring an HTTP URL overrides Socket Mode. Choose one ingress transport and make the corresponding runtime, credential, retry, and operational requirements explicit.

### 6.5 A public endpoint is not proof of secure ingress

The public Sprite URL was not considered sufficient by itself. The deployment was checked through public health/readiness endpoints and an unsigned interaction was rejected with HTTP 401 without side effects.

The service must verify signed requests before processing payload data. It should also enforce request-body limits, timestamp freshness, team/channel restrictions, and identity mapping.

### 6.6 Keep the response path short

Slack expects an acknowledgement quickly. The synchronous handler should authenticate, validate, map identity, and durably record/deliver the decision. The durable Flow then processes asynchronously.

The POC measured the actual signed request path over PostgreSQL and asserted the three-second budget. Measuring only a mocked signature check would not have established the end-to-end acknowledgement contract.

---

## 7. Database and persistence lessons

### 7.1 Pin the database compatibility target

The project established PostgreSQL 18 as the compatibility target for the v0.2.0 framework work. Local development and verification used Docker PG18; Neon PostgreSQL was selected as the hosted deployment target. PG19 was deferred rather than allowed to expand the release matrix.

This is a useful engineering discipline: pin one known compatibility target for a release, verify it thoroughly, and handle future versions deliberately.

### 7.2 Use a direct Neon connection for session-dependent behavior

The live deployment plan selected Neon's direct, non-pooled PostgreSQL endpoint with SSL. This mattered because durable runtime/worker behavior can depend on connection semantics; a transaction-pooling endpoint should not be substituted without verifying compatibility with the runtime's actual database behavior.

The deployed service checked `SELECT version()` before running migrations and used a bounded connection pool. The DSN was supplied via a protected file, not printed or embedded in source.

### 7.3 Production bootstrap must be non-destructive

R5 explicitly distinguished production `NewService` bootstrap from test setup. Production bootstrap performed migrations and non-destructive DDL; test-only reset behavior remained separate.

A test proved that a pre-existing row survived service initialization.

General rules:

- Never let production startup truncate or seed test data.
- Prefer journaled/additive/idempotent migrations.
- Treat schema drops and destructive changes as explicit migration operations.
- Test bootstrap against a database containing pre-existing data.
- Make startup fail closed when the database version or schema preconditions are not met.

### 7.4 Constraints and migrations evolve together

The unique subject index added for approval-creation convergence was a useful example of expressing a business invariant in the database. It also required attention to existing rows and migration behavior. A unique index can fail loudly if historical duplicates exist; that is preferable to silently permitting an invariant violation, but migration preconditions and remediation must be understood.

A later review also noted that a newly introduced `last_error` column did not have an additive migration path for a pre-existing database. It had no impact on the then-nonexistent production database, but the general lesson is to verify schema upgrades from realistic prior states, not only fresh databases.

---

## 8. Deployment and operational architecture

### 8.1 Keep workload boundaries explicit

The `hello` Sprite already hosted an Ember HTTP service on port 8080. The approval ingress could not safely take over that single HTTP service slot. The correct response was to provision a dedicated `slack-ingress` Sprite, not stop or replace an unrelated workload.

This is a general operational rule:

- Inspect existing workloads before provisioning.
- Never assume a shared Sprite is disposable.
- Treat a public URL and the single HTTP service slot as owned resources.
- Prefer an isolated workload boundary when ownership or lifecycle differs.

### 8.2 Make the target explicit on every mutating task

A corrected Taskfile plan removed the default `SPRITE=hello`. Every production Sprite task required an explicit target and guarded against accidentally mutating `hello`.

This is an important lesson for infrastructure automation. A safe default is sometimes “no target,” not “the most familiar target.” Destructive or externally visible tasks should require explicit identity and should print/verify the target before acting.

### 8.3 Use supervised service lifecycle, not assumptions

The Sprite environment used `sprite-env` services and a supervised service model. The implementation did not assume root access or systemd. The service handled startup, health/readiness, signal shutdown, River draining, and database pool closure.

Operational code must match the actual execution environment. A deployment package that assumes systemd or root-level installation can be incompatible with an environment that runs as a non-root user and uses a different service manager.

### 8.4 Separate health from readiness

The service exposed:

- `/healthz`: process is alive.
- `/readyz`: required dependencies are available (including database readiness).

This distinction helps operators distinguish a process that exists from one that can safely accept business traffic. The Reviewer checked both live and failure behavior, including readiness returning 503 after the service/database was closed.

### 8.5 Shutdown order is part of correctness

The R5 service used the order:

1. Stop accepting/drain HTTP requests.
2. Drain/stop River workers.
3. Close the database pool.

Closing the database before workers or active handlers have drained can turn orderly shutdown into data loss or failed in-flight operations. Shutdown should be bounded, idempotent, and tested for ordering. Signal handling should ensure cleanup runs even on error paths.

The final review verified the intended order and idempotent close. It also noted that the River stop path used an unbounded background context; this was assessed as safe in the reviewed environment but remains an operational detail to consider when hardening shutdown budgets.

### 8.6 Make rollback a first-class task

Deployment is not complete without a defined rollback path. The Taskfile plan included a rollback task that stops the service and restores URL authentication. Rollback should be tested or at least verified against the actual platform behavior before it is needed.

---

## 9. Security engineering lessons

### 9.1 Fail closed at every trust boundary

The POC used multiple independent controls:

- Raw-body HMAC signature verification.
- Timestamp freshness window.
- Constant-time comparison.
- Body-size limit.
- Team and channel restrictions.
- Explicit Slack user-to-principal mapping.
- Framework-level permission checks.
- Per-approval approver allowlist.
- Revision/state revalidation in the transaction.
- Protected signing-secret and database DSN files.
- Startup configuration validation.

No single control substitutes for the others. Identity mapping is not authorization; a valid signature is not authorization; a UI button is not authorization; and a successful HTTP acknowledgement is not proof that a business decision has been applied.

### 9.2 Protect credentials by channel and purpose

The final deployment separated credentials according to their trust boundary:

- Outbound Slack token: held in Fly Custom Connector and injected for approved outbound API access.
- Slack signing secret: protected file on the ingress Sprite, used only to verify inbound signatures.
- Neon DSN: protected file on the Sprite, readable only by the service identity.

Protected directory and file modes were `0700` and `0600`, respectively. Checks inspected file metadata and readability without printing or reading secrets into evidence.

### 9.3 Redact logs and evidence by construction

A log redaction test captured real structured logger output and verified the secret and DSN were absent. Evidence artifacts carried digests, test results, and configuration schema, not credential values.

Avoid relying on developer discipline alone. Use types and logging APIs that make accidental credential rendering difficult; test captured output; scan source, history, artifacts, and logs; and ensure diagnostic methods redact sensitive fields.

### 9.4 Avoid broad connector authorization

The review discovered a Custom Connector with `allow_all=true`. This was treated as a policy concern because it authorized more Sprites than necessary. The corrective direction was to narrow access to the required Sprite audience while preserving existing approved workloads.

The lesson is to review connector audience, allowed methods, token scopes, and service identity as one authorization design. A secure secret store does not make an overly broad connector policy safe.

### 9.5 Never trust names when identity matters

The Slack display name `Sprites Bot` did not identify the developer app that owned it. The API probe and admin UI showed distinct app IDs and bot user IDs. The correct approach was to verify stable identifiers and use the signing secret belonging to the app that actually posted the card.

This lesson generalizes to OAuth clients, webhook providers, deployment targets, database roles, and cloud resources: resolve the stable ID before delivering credentials or changing configuration.

---

## 10. Testing and verification strategy

### 10.1 A green build is only one layer of evidence

The POC used gates spanning:

- Go build and unit tests.
- Miniapp build and tests.
- PostgreSQL/River integration tests.
- Signature verification table tests.
- Acknowledgement latency.
- Contract matching.
- Admission checks.
- SDK vendoring.
- Secret scanning.
- Reference checkout integrity.
- Live click acceptance.

This layered approach is more meaningful than one large “tests passed” statement because each gate addresses a different failure class.

### 10.2 Test the real boundary when the claim is about the real boundary

Several review findings reinforced this principle:

- The allowlist-negative test initially failed at the wrong authorization layer; it was corrected to reach `AuthorizeDecision` and assert the specific error.
- Production mux wiring needed an execution test, not merely source inspection.
- Captured-log redaction needed an actual logger-output test, not only a `String()` redaction test.
- Acknowledgement latency needed the real signed handler and PostgreSQL transaction, not a mocked function.
- Retry recovery needed a real River worker and durable PostgreSQL state, not a direct helper invocation alone.

A test should state what it proves and make it impossible to pass through an unrelated path.

### 10.3 Use adversarial scenarios, not only happy paths

For a durable workflow, the minimum useful test matrix includes:

- Duplicate inbound delivery.
- Two different interactions close together.
- Stale revision.
- Unauthorized principal.
- Concurrent approval attempts.
- Crash after durable commit but before HTTP acknowledgement.
- First outbound post failure followed by retry.
- Crash after acquiring a lease.
- Crash after provider acceptance but before recording success.
- Lease expiry and concurrent reclaim.
- Retry limit and dead-letter transition.
- Restart recovery.
- Graceful shutdown while work is in flight.
- Missing/invalid configuration.
- Wrong provider team/channel.
- Malformed and oversized payloads.

The final v7 POC did not trigger every retry/expiry scenario live. Its final Reviewer report explicitly distinguished live evidence from tests and mechanism evidence. Preserve that discipline.

### 10.4 Fresh runs and reproducible gates matter

The Reviewer independently re-ran the applicable non-live gates, used fresh test runs where appropriate, and reproduced SDK vendoring in disposable clean clones. This helped distinguish real verification from cached or environment-dependent results.

A reproducible result should include:

- Exact commit.
- Exact plan/design digest.
- Exact command/task identity.
- Environment/database version.
- Exit status.
- Individual test verdicts.
- Evidence artifact hash.
- Dependency provenance.

### 10.5 Test repository provenance, not only application behavior

The first R1 review found vendored Slack code copied from an uncommitted sibling repository. The implementation worked in the dirty working environment, but a clean checkout would lose Block Kit support during re-vendoring.

The repair was to commit the dependency change in its own repository, record the dependency commit, re-vendor, and prove byte-identical output from clean clones.

**Lesson:** A test passing on the implementer's machine does not prove the result can be reconstructed from committed source.

### 10.6 Keep historical evidence honest

When the delivery guarantee changed from an overclaimed “exactly one message” to honest at-least-once delivery, the historical report was accepted as a superseded point-in-time artifact rather than silently rewritten. The current documentation and records reflected the corrected guarantee.

Evidence should be immutable or clearly versioned. Corrections should be additive and traceable, not hidden by overwriting history.

---

## 11. Sidekick governance lessons

### 11.1 Owner intent is the authority boundary

Sidekick's central rule is bounded autonomy: implement exactly what the Owner authorized, no more and no less.

An approved plan is not permission to change adjacent systems, rewrite architecture, publish an endpoint, deliver a credential, or send a live message unless those actions are within the recorded authorization.

The POC repeatedly separated:

- Plan approval.
- Implementation authorization.
- Deployment authorization.
- Public URL publication.
- Secret delivery.
- Slack app configuration.
- Live human interaction.

These are distinct decisions because they have different risk and reversibility.

### 11.2 Digests bind approval to a specific plan

The use of plan/design SHA-256 digests helped ensure that the implemented scope matched the approved plan. If the plan changes, its digest changes and approval must be reconciled.

A digest does not prove a plan is correct. It proves which exact plan was approved. Correctness still requires design review, implementation verification, and independent assessment.

### 11.3 Keep Implementer and Reviewer roles independent

The Implementer changes code and produces evidence. The Reviewer reads the target commit and evidence independently, re-runs gates, and issues a disposition.

The POC demonstrated why this matters:

- Reviewers found a hidden vendor provenance defect.
- Reviewers found an escalation failure path that could permanently lose an event.
- Reviewers detected a vacuous authorization test.
- Reviewers identified missing production mux and shutdown test evidence.
- Reviewers corrected a mislabelled environment in the live gate record.

These were not merely stylistic comments. They improved correctness, security confidence, and operational truthfulness.

### 11.4 Review dispositions should be proportional

The project used distinctions such as:

- **APPROVE:** required evidence is sufficient and no material findings remain.
- **APPROVE WITH REMEDIATIONS:** the architecture may be sound, but bounded defects or evidence gaps must be closed.
- **REJECT:** serious defects or structural violations invalidate the implementation.

A missing test is not automatically an architectural blocker, but it should not be silently treated as proven behavior. A live gate that requires Owner action should not be marked failed simply because it was not authorized, but it must not be claimed as passed.

### 11.5 Ledger and commit accounting are part of engineering integrity

The POC exposed cases where task-only commits or environment labels needed better reconciliation. Commit records, implementation lifecycle events, gate results, and evidence artifacts should agree.

A robust process should record all commits that form part of the deliverable, not only the final code commit. If a record is wrong, add a correction with the actual environment or commit identity; do not obscure the discrepancy.

### 11.6 Evidence should be independently reproducible

A useful evidence artifact includes:

- Target commit and tree identity.
- Approved design and plan digests.
- Dependency provenance.
- Framework pin and module identity.
- Configuration schema (not secrets).
- Reference HEAD/tree digests.
- Complete gate output.
- Individual test verdicts.
- Live acceptance transcript where applicable.
- Clear distinctions between demonstrated, mocked, not run, and inferred behavior.

The Reviewer should compare verdict sets, not just totals. “52 tests passed” is weaker than proving that the exact expected test names and verdicts match the artifact.

---

## 12. Zero-CLI and Taskfile-first developer experience

### 12.1 Taskfiles are the supported operational interface

A central Owner requirement was that the user should not have to enter terminal commands. Technical work should be performed through documented Taskfile tasks.

The established rule is:

- Use existing Taskfile tasks for build, test, verification, deployment, service management, and evidence operations.
- If an operation lacks a task, create and validate the task before executing it.
- Do not ask the Owner to run ad hoc shell, Go, Docker, Fly, Git, SQL, or script commands.
- Report task names and results for visibility, not commands for the Owner to copy.
- Request Owner action only when it is genuinely an authority or secure-UI action.

### 12.2 Taskfiles should be safe orchestration, not opaque wrappers

A Taskfile task should have:

- A clear name and documented purpose.
- Explicit inputs and safe defaults.
- Fail-closed preconditions.
- Idempotency where possible.
- Clear success/failure output.
- No credential printing.
- A bounded scope.
- Dependencies that make execution order explicit.

Thin scripts may implement detailed operations, but the Owner-facing operational interface remains the Taskfile.

### 12.3 Do not use a dangerous default target

The dedicated Sprite plan removed the default `SPRITE=hello` and required an explicit target for every production Sprite operation. A guard refused the protected `hello` target for this workflow.

This is an important pattern for infrastructure tooling:

- Missing target should fail, not silently select a familiar environment.
- Mutating tasks should verify target identity.
- Destructive tasks should require explicit confirmation or separate Owner authorization.
- Rollback should target only the resource created/managed by the approved plan.

### 12.4 Separate Owner actions from technical actions

The Owner's role should be limited to actions that require human authority or secure UI access, such as:

- Providing protected credentials through an approved file-placement interface.
- Changing a Slack app setting.
- Performing a human approval click.
- Authorizing public URL publication or deployment where required.

The Implementer should handle the technical steps through Taskfiles and should not shift routine operational work to the Owner.

### 12.5 Secure file placement must be a real interface

A plan that lists protected file paths is not enough. The secure file-placement mechanism itself must be established and verified.

The POC used a protected host directory and a Taskfile-managed transfer to the target Sprite. The target directory was `0700` and files were `0600`; the transfer and verification avoided rendering file contents.

Never fall back to pasting secrets into chat, command-line arguments, logs, or an unprotected temporary directory.

---

## 13. Repository and dependency management

### 13.1 Repository boundaries must be explicit

The broader `/home/chaschel/Documents/go/sprites` directory contained multiple workspaces rather than one Git repository. The publish plan therefore distinguished the actual repository whose module path was `github.com/PithomLabs/sprites` from sibling workspaces.

The Owner selected the existing `slack-approvals` repository and its 15-commit history, rather than creating a new umbrella repository that would discard nested histories.

The general lesson is to inspect repository boundaries before publishing or restructuring. A workspace directory is not necessarily a repository root.

### 13.2 Run secrets scanning before publication

The GitHub publication plan required scanning:

- Working tree.
- Staged files.
- Untracked files.
- Complete Git history.

A scan must run before creating/pushing content to the remote. If a credible secret is found, stop, report only redacted findings, and remediate under an explicit history-preservation policy.

A current-tree scan alone is inadequate because deleted secrets may remain in earlier commits.

### 13.3 Preserve history and verify the remote

The approved publication direction was to preserve the existing repository history, create a private GitHub repository, push without force, and verify remote HEAD/tree equality.

The plan was approved, but approval of a plan is not proof that the push occurred. Record the actual remote creation, push, and verification outcomes separately.

---

## 14. Framework growth and change discipline

### 14.1 Do not promote every application helper into the framework

The POC intentionally kept Slack signature verification, payload decoding, channel checks, and application-specific wiring in the application/host boundary. No new framework primitive was required.

This was the correct restraint. A framework should grow only when a capability is:

- Reusable across genuinely different applications or providers.
- Expressible as a stable contract.
- Necessary to preserve an important invariant.
- Small enough to maintain as framework surface area.
- Supported by evidence from more than one use case, where practical.

A one-off integration need should not automatically become a framework feature.

### 14.2 Freeze the framework deliberately

The project direction included a validated framework baseline and a growth-gate philosophy. A freeze is not “never change the framework”; it means changes require evidence, compatibility analysis, explicit review, and a versioned release decision.

For each proposed framework addition, ask:

1. What concrete application problem cannot be solved cleanly today?
2. Why does the capability belong in the framework instead of an application adapter?
3. What invariant does it enforce?
4. What API contract changes?
5. What is the compatibility and migration story?
6. What tests prove it?
7. Can a coding agent use it without bypassing existing rules?

### 14.3 Stable API versions reduce agent ambiguity

The v7 POC repeatedly checked that the API v3 contract fingerprint remained unchanged. This made it possible to evolve the application integration and deployment without silently changing the framework contract.

Coding agents should be directed to use the approved API version and provided with Skills, examples, static checks, manifests, and admission rules that make violations visible.

---

## 15. Turning engineering lessons into commercial advantages

The architecture can support a commercial offering, but customers pay for operational outcomes rather than the internal framework vocabulary.

### 15.1 Commercialize repeatable business outcomes

Potential product categories include:

- Purchase and vendor approvals.
- HR and workforce exceptions.
- Payroll adjustments and corrections.
- Expense and refund approvals.
- Access and entitlement approvals.
- Customer escalation workflows.
- Multi-step compliance and operations processes.

The strongest initial wedge discussed was workforce/payroll exception management, particularly where a business has multiple locations, managers, and recurring approval bottlenecks.

### 15.2 Start service-led, then productize

A practical solopreneur sequence is:

1. Sell one bounded workflow implementation as a managed service.
2. Observe which parts repeat across customers.
3. Turn the common workflow into a standardized Miniapp/template.
4. Charge recurring fees for the application and its operation.
5. Distribute through consultants, MSPs, or vertical partners once deployment and support are standardized.

Sidekick can govern the delivery process internally. Miniapp Studio can make the resulting products repeatable. This is a business strategy, not yet proof of market demand; validate willingness to pay with real customers before building a broad product portfolio.

### 15.3 The differentiator is governed delivery plus durable execution

The combined proposition is stronger than “AI writes apps” or “a workflow engine runs jobs.”

It is:

> Turn business intent into software through an approved, independently reviewed delivery process, then operate that software with explicit authorization, durable workflows, recoverable effects, and auditable outcomes.

Do not market unverified claims such as complete autonomy, zero failures, exactly-once external delivery, or universal compliance. Show the concrete process, the controls, the evidence, and the measured business result.

---

## 16. Common failure modes and what they teach

| Failure mode observed or identified | Lesson | Better engineering practice |
|---|---|---|
| Dirty sibling dependency copied into vendor | Local success may depend on uncommitted state | Commit dependency, record provenance, clean-clone re-vendor |
| Escalation claim persisted before failed post | A durable claim can permanently suppress needed work | Explicit delivery state, lease release, durable recovery |
| Retry treated as exactly-once | External acknowledgement can be ambiguous | State at-least-once semantics and duplicate window honestly |
| Negative test rejected at earlier layer | Green test may not prove intended security control | Assert the specific expected control/error executes |
| Production mux only inspected, not exercised | Source inspection does not prove wiring | Test real mux with real dependencies where the claim requires it |
| README retained stale exactly-once wording | Documentation can outlive and contradict implementation | Versioned, traceable corrections and clear supersession |
| Slack display name assumed to identify app | Names are not stable security identities | Compare App ID and bot user ID |
| Socket Mode remained enabled | Transport configuration affects callback path | Explicitly choose Socket Mode or HTTP Request URL |
| Existing Sprite service occupied HTTP slot | Shared platform resources have ownership | Preserve unrelated workloads; provision a dedicated Sprite |
| Production service defaulted to `hello` | A default can target the wrong environment | Require explicit target and fail-closed guard |
| Connector allowed all Sprites | Secret storage alone does not constrain audience | Narrow connector authorization and method scope |
| Live test not run without Owner authorization | Not-run is not pass or defect | Record NOT RUN; request explicit authorization |
| Service startup mixed with destructive test reset | Test convenience can threaten production data | Separate production-safe bootstrap from test reset |
| Approval creation pre-check without uniqueness | Concurrent requests can both pass pre-check | Database uniqueness plus transactional conflict handling |
| Incomplete evidence output | A total gate count hides missing test verdicts | Store full output and individual verdict identities |
| Unrecorded operational commits | Final source state may not be fully traceable | Record every deliverable commit and reconcile ledger history |

---

## 17. Recommended engineering checklists

### 17.1 Miniapp design checklist

- [ ] Business entities, states, transitions, and invariants are explicit.
- [ ] Business logic uses the approved Miniapp API version.
- [ ] External adapters are thin and do not own business state.
- [ ] Identity mapping and authorization are separate.
- [ ] Authorization is revalidated at the point of effect.
- [ ] Revision/state fencing prevents stale writes.
- [ ] Unique constraints backstop concurrency invariants.
- [ ] Waits persist and resume through durable runtime infrastructure.
- [ ] No transaction is held open across human wait time.
- [ ] Effects have explicit idempotency/retry semantics.
- [ ] External delivery guarantees are described honestly.
- [ ] Failure and recovery states are observable.

### 17.2 Durable workflow checklist

- [ ] Work is persisted before external acknowledgement.
- [ ] Duplicate event identity is stable and scoped to the business operation.
- [ ] Crashes after commit but before acknowledgement converge safely.
- [ ] Pending work has a durable recovery driver.
- [ ] Leases have expiry and stale-worker protection.
- [ ] Retry counts and last errors are persisted.
- [ ] Retry limits and dead-letter behavior are explicit.
- [ ] Concurrent claims are tested against the real database.
- [ ] Ambiguous provider acknowledgement is documented.
- [ ] Restart and shutdown recovery are tested.

### 17.3 Security checklist

- [ ] Raw inbound request is bounded and verified before parsing.
- [ ] Signature comparison is constant-time.
- [ ] Timestamp/replay window is enforced.
- [ ] Tenant/team/channel identity is validated.
- [ ] External identities map to explicit application principals.
- [ ] Per-resource authorization is enforced by the application.
- [ ] Secrets are stored at the correct deployment boundary.
- [ ] Logs and evidence redact credentials and sensitive request values.
- [ ] Connector access is limited to required Sprites and methods.
- [ ] Startup fails closed on missing or invalid configuration.
- [ ] Public endpoints are not published before readiness and authorization.

### 17.4 Deployment checklist

- [ ] Target Sprite/resource is explicit; no dangerous default.
- [ ] Existing workloads are inventoried and preserved.
- [ ] Production bootstrap is non-destructive.
- [ ] Database version is checked before migrations.
- [ ] Connection mode supports the runtime's actual behavior.
- [ ] Pool size is bounded.
- [ ] Only necessary artifacts are synchronized.
- [ ] Secrets are transferred through an approved secure interface.
- [ ] Service is supervised by the platform-native mechanism.
- [ ] Health and readiness are distinct and tested.
- [ ] Shutdown drains HTTP, workers, then database connections.
- [ ] Rollback is defined and tested.
- [ ] Public URL and live operations have explicit authorization.

### 17.5 Sidekick delivery checklist

- [ ] Owner intent is explicit and bounded.
- [ ] Existing state and ledger are reconciled before planning.
- [ ] Plan/design digest is approved.
- [ ] Implementer role and credential are used only for implementation.
- [ ] Taskfile-first/zero-CLI rule is enforced.
- [ ] All changes are committed and provenance recorded.
- [ ] Gates are reproducible and evidence is complete.
- [ ] Reviewer is independent and read-only.
- [ ] Findings distinguish structural defects from missing evidence.
- [ ] Live/Owner-only gates are not silently treated as passed.
- [ ] Final completion is supported by Reviewer disposition and lifecycle records.

---

## 18. What the v7 POC proved—and what it did not

### Demonstrated

The reviewed final state established:

- The dedicated `slack-ingress` Sprite ran the HTTP ingress service.
- The service used Neon PostgreSQL 18 and the miniapps Slack app.
- Outbound posting used the Fly Custom Connector; inbound verification used the app's signing secret at the Sprite boundary.
- The Owner's real approval click was recorded with the expected approved state and revision increment.
- A signed live harness request returned successfully within the acknowledgement budget and applied the decision once.
- Internal duplicate decision delivery converged without reapplying the business transition.
- Unsigned ingress was rejected.
- Public health and readiness probes succeeded.
- The final evidence recorded 13/13 gates as passing, including the live-click gate.
- The final independent Reviewer issued APPROVE and considered `implementation.completed` justified.
- Miniapp Studio, the pinned reference checkouts, and the pre-existing `hello`/Ember service were preserved.

### Not demonstrated live in that final interaction

The final Reviewer explicitly noted:

- No live retry event was triggered during the final acceptance interaction; retry convergence relied on prior tests and mechanism verification.
- No live expiry was triggered during the final acceptance interaction; escalation relied on prior tests and live runtime/deployment evidence.
- Final-card posting was not independently evidenced either way in that final review.

These limits do not invalidate the accepted POC, but they matter when describing exactly what was proven. A future operational soak could exercise live expiry and escalation against the deployed environment.

### Not implied by POC completion

The completed POC does not by itself prove:

- Readiness for unrestricted customer production.
- Every possible provider retry or outage scenario.
- Multi-tenant commercial operation at arbitrary scale.
- Regulatory compliance for payroll or HR data.
- Universal connector security for every future provider.
- Zero operator intervention.
- External exactly-once Slack delivery.

Future commercial deployment requires its own customer, security, privacy, operational, and service-level acceptance.

---

## 19. Final principles

The most reusable lessons can be summarized as follows:

1. **Business state is authoritative; messages are transport.** A Slack card is not the approval record.
2. **Persist before acknowledging.** Never report success for work that has not been durably accepted.
3. **Revalidate at the point of effect.** A decision must still be authorized and current when it is applied.
4. **Use constraints as correctness controls.** Application pre-checks cannot replace database uniqueness and transactional serialization.
5. **Treat external effects as ambiguous.** At-least-once delivery with explicit duplicate handling is more honest than an unsupported exactly-once promise.
6. **Every pending state needs recovery.** Durable rows without a recovery driver are stranded work.
7. **Separate framework, adapter, and business logic.** Reuse stable primitives; keep provider-specific details at the edge.
8. **Test the control you claim to test.** A negative test that fails at the wrong layer proves the wrong property.
9. **A clean checkout is part of correctness.** Dependency provenance and reproducible builds matter as much as local test results.
10. **Govern autonomy with evidence.** Approved scope, independent review, and traceable records make agent-assisted development accountable.
11. **Make operations repeatable through Taskfiles.** The supported path should be safe, documented, idempotent, and fail closed.
12. **Preserve human authority.** Technical automation does not authorize secrets, deployments, public exposure, or business decisions by itself.
13. **Sell outcomes, not mechanisms.** Customers pay for reliable business processes, not the internal complexity required to implement them.

The central engineering and business thesis is:

> A durable Miniapp turns validated business intent into a controlled, recoverable outcome. Sidekick ensures that the software producing that outcome is itself built and changed through an approved, independently verifiable process.

That combination—not a generic bot, agent, or workflow builder—is the foundation worth developing further.

---

## Appendix A — Key implementation and review milestones

This summary is for orientation. The Sidekick ledger, approved plans, commits, and evidence artifacts remain authoritative.

| Milestone | Engineering lesson |
|---|---|
| P1 approval workflow | Durable wait/resume, transactional application, revision fencing, duplicate convergence |
| P1.1 corrections | Timeout escalation must be durable; approval cards must carry required business context |
| P2 inbound Slack | Verify raw signed requests, map identity, durably deliver decisions, acknowledge only after commit |
| First independent P2 review | Vendor provenance, failed-post retry loss, missing refusal tests, absent runnable service must be surfaced |
| P2 remediation | Honest at-least-once delivery, correct interaction identity, real allowlist test, clean vendoring |
| R5 production readiness | Runnable service, startup validation, recovery sweep, dead-lettering, health/readiness, orderly shutdown |
| R5 remediation | Test the real production mux, captured logs, configuration failures, and shutdown order; keep evidence complete |
| FR-3/FR-4 | Approver updates must be transactional/idempotent; creation channel must match ingress channel |
| Slack app identity investigation | App IDs and bot IDs, not display names, determine credential ownership |
| Custom Connector pivot | Outbound token in Connector; inbound signing secret at Sprite boundary |
| Dedicated Sprite deployment | Preserve unrelated workloads; explicit target; narrow connector audience; minimal artifact sync |
| Live POC acceptance | Real Owner click, signed callback, internal exactly-once effect, complete evidence, independent APPROVE |
| GitHub publication planning | Scan working tree and complete history before push; preserve existing repository history |

## Appendix B — Status and provenance note

At the point this synthesis was requested, the final live POC had received an independent Reviewer **APPROVE** disposition and the v7 lifecycle was considered complete. A subsequent GitHub publication plan was approved for the existing `slack-approvals` repository, to be published privately as `github.com/PithomLabs/sprites`, preserving its existing history and running a comprehensive secrets scan before any push. The plan approval itself should not be confused with evidence that the repository has already been pushed; the actual publication result must be checked in the current Sidekick ledger and GitHub remote.
