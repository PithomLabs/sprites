# Durable by Construction: Building Business Flows with Miniapp Studio API v3

An approval looks like a function call and behaves like a small workflow. Someone
requests a decision, a human takes minutes or hours to make it, the process may restart
in between, and the final state change must happen exactly once. Most Go services end up
reimplementing that workflow - a queue, a state table, retry logic, and a lock around the
final update - before they write a line of business code.

Miniapp Studio API v3 flips that: the Miniapp declares *what* the business logic is, and
the framework owns delivery, durability, authorization and recovery. This article walks
through the actual machinery of a Slack-driven approval Miniapp and where each
responsibility lands.

## Declaring an approval, not an endpoint

The heart of the Miniapp is a signal declaration, not HTTP handlers:

```go
var ApprovalSignal = sdk.Approval[FlowInput, string, SubjectView]("approval.decision",
	sdk.RequirePermission("approval.decide"),
	sdk.Expires(ApprovalExpiry),
	sdk.Authorize(AuthorizeDecision),
	sdk.BindTo(BindApprovalSubject),
)
```

This single declaration carries four distinct concerns. It names the signal and its
permission; it gives the approval a business expiry; it names a pure authorization
function that revalidates the acting principal against the approvers of *that* approval;
and it binds the decision to an exact subject revision, which the engine later uses for
fencing. A mapped Slack identity is an identity, never a permission.

## The lifecycle

The durable Flow is short: post the approval card as an Effect, `Wait` for the decision,
apply it through `TxApproval`, post the final state as another Effect. The interesting
part is the middle:

```go
// miniapp/flow.go (condensed)
raw, err := sdk.Wait(ctx, "await-decision", sdk.Signal[string]{Name: "approval.decision"})
if err != nil {
	return "", err
}
state, err := sdk.TxApprovalAs(ctx, "apply-decision", "approval.decision",
	func(w sdk.Writer) (string, error) {
		newState := map[string]string{"approve": "approved", "reject": "rejected",
			"request_changes": "changes_requested"}[decision]
		_, err := w.DB().Exec(w.Context(),
			`UPDATE approval_requests SET state = $2, subject_revision = subject_revision + 1, updated_at = now()
WHERE approval_id = $1 AND state = 'pending' AND $2 <> ''`, in.ApprovalID, newState)
		return newState, err
	})
```

`Wait` parks the workflow in PostgreSQL; nothing is held in memory while a human thinks.
When a decision arrives, the engine revalidates the accepted subject revision under row
lock *before* the callback body runs, and a drifted revision voids the approval instead of
applying a stale decision. The `UPDATE` guard is defense in depth, not the guarantee.

## Classes apply per operation

Execution classes describe each operation, not the whole Miniapp:

- **Class A** - synchronous transactional Commands. The POC uses them to start the
  approval (starting the Flow and writing the correlation row in one transaction) and to
  deliver a decision.
- **Class B** - independently retryable background work. No Class B Miniapp operation is
  declared; the only retryable background job is host-owned escalation recovery, with
  leases and bounded attempts.
- **Class C** - bounded resumable batches. This POC does not use Class C at all.
- **Class D** - durable Flows. The approval itself: waiting, expiry, resumption, and
  transactional application.

## What the framework owns

Delivery rides River over PostgreSQL. The decision command runs one transaction that
inserts a delivery-dedupe row and calls `DeliverEvent`; if either fails, both roll back,
so a committed dedupe record can never swallow an event. Effects are journaled, fenced
and reconciled by the engine; adapters implement `Call`, `Reconcile` and `Classify`,
while retries, leases and replay belong to the runtime.

That split produces two different guarantees, and it is worth stating them precisely:
external delivery to Slack is **at-least-once** - a provider accepting a message whose
acknowledgement is lost can duplicate it - while internal application of the business
decision is **exactly-once**, protected by revision fencing and idempotent records.

## Governed delivery

This POC was built under Sidekick, an engagement ledger where intents, approved design
digests, implementation commits and per-gate verification evidence are recorded, and an
independent reviewer reproduces the gates before acceptance. That governance did not
change the code; it made claims checkable.

## The lesson

Durable business applications should treat correctness and recovery as framework
responsibilities, not application-level afterthoughts. If your handler has to remember
what it was doing after a crash, you are building a workflow engine whether you planned
to or not. Declare the decision, bind it to its subject, and let the engine own the
waiting.
