The next review should be a **scoped, adversarial Reviewer delta review**, not another full P2 architecture review. Its purpose is to challenge whether the previous findings were genuinely fixed, particularly the escalation retry mechanism and dependency provenance.

Use this prompt with the coding agent:

# Scoped Adversarial Delta Review — P2 Remediation Commit

## 1. Objective

Conduct an independent, adversarial delta review of the P2 remediation implementation, following the established Sidekick process and **Reviewer role**.

The previous independent review disposition was:

**APPROVE WITH REMEDIATIONS**

This review determines whether the required remediations have genuinely resolved the previous findings, whether the new implementation introduced regressions, and whether the regenerated evidence is trustworthy.

This is a review assignment, NOT an implementation assignment.

## 2. Target and governing records

**Target repository:** `github.com/PithomLabs/sprites`

**Target commit:**\
`681b5da33dcd0fbde23e0bebbcdfde5d60726741`

**Dependency provenance:**\
`slack-poc@732dba1a70f4519a176b9161429d49745114475d`

**Evidence artifact:**\
`art_668744b3fd746a98dc66d236`

**Reported evidence digest:**\
`b0831d5c…b7a`

**Reported implementation state:**

- 12/13 v7 gates PASS.
- `live:click` NOT RUN.
- `implementation.blocked` recorded at ledger sequence 191.

Governing materials:

- Approved v7 design and its recorded digest.
- Approved P2 plan and its recorded digest.
- Previous independent P2 review report and disposition.
- Approved P2 remediation plan.
- Current remediation report.
- Existing P1/v6 baseline and evidence.
- Sidekick AGENTS.md, Reviewer instructions, skills, and governance records.

The previous findings F1–F6 and G1 are the baseline for this delta review.

## 3. Sidekick Reviewer process

Before reviewing:

1. Perform the established Sidekick cold start as Reviewer.
2. Reconcile the complete relevant ledger history, latest approved design and plan, implementation lifecycle, target commit, and evidence artifact.
3. Use exclusively the Reviewer credential and authorized read-only capabilities.
4. Independently inspect the actual target commit and relevant sibling repository.
5. Confirm the Owner's explicit acknowledgement of the module rename recorded under G1.
6. Verify that the Slack POC dependency commit has its own required provenance and review record.
7. Do not rely on the implementation report as proof of correctness.

Do not use the Implementer identity or credential.

Preserve the read-only constraint. No source, test, manifest, documentation, skill, ledger, or reference-checkout modifications.

## 4. Adversarial review scope

Concentrate on the following findings and their remediation evidence.

### A. R1 — Dependency provenance (F1)

Target: `slack-poc@732dba1a70f4519a176b9161429d49745114475d`

Independently verify:

- The Slack POC changes are committed in the correct repository.
- The dependency commit has the required independent review/provenance.
- The sibling repository is clean.
- Both vendored copies derive from the committed dependency.
- Block Kit support is present in the committed dependency, not merely in a dirty working tree.
- Both approvals modules reproduce the same vendored output from a clean checkout.
- The skill manifest digest corresponds to the committed dependency.
- `sdk:vendor` succeeds independently in a disposable clean clone.

Adversarial question:

Can another developer clone the repositories at their recorded commits, regenerate vendor dependencies, and obtain exactly the same implementation without access to the implementer's working directory?

A PASS requires proof.

### B. R2 — Durable escalation delivery (F2)

This is the highest-priority correctness review.

The implementation claims a durable at-least-once state machine with:

- Pending and posted states.
- Lease-guarded claims.
- Lease release on failure.
- A River retry worker.
- `RecoverPendingEscalations` for crash recovery.
- Durable recovery of expired leases.

Inspect the complete implementation, not just the tests.

Challenge these scenarios:

1. First Slack post fails. Does a subsequent attempt retry successfully?
2. Process crashes after acquiring a lease but before posting.
3. Process crashes after Slack accepts the message but before `posted` is committed.
4. Lease expires while the original worker is still executing.
5. Two concurrent workers attempt to claim the same escalation.
6. A stale worker attempts to update a record after another worker has acquired a new lease.
7. Slack returns a 429 or transient gateway/network error.
8. A retry worker crashes while processing a retry.
9. Pending work survives process restarts.
10. Recovery discovers pending or expired-lease work without requiring manual intervention.

Verify:

- Claims and state transitions are transactionally safe.
- Lease ownership and expiry prevent stale workers from corrupting newer claims.
- Retry scheduling is durable.
- Recovery is actually wired into the retry mechanism.
- Permanent failures do not create infinite silent loops.
- Posted state is recorded only when the delivery result supports that conclusion.
- No failed delivery is silently marked as completed.

**Delivery guarantee:**

The approved guarantee is at-least-once, not externally exactly-once.

Challenge whether AC14 accurately describes the duplicate window. Duplicates must be acknowledged as possible whenever the external delivery outcome is ambiguous, including Slack accepting a post while its acknowledgement is lost.

Verify that no code, documentation, test, or evidence still claims unconditional exactly-once delivery.

Require actual failure-path, concurrency, lease-expiry, and crash-recovery evidence.

Do not accept a test that merely invokes the retry function twice without exercising the durable recovery mechanism.

### C. R3 — Interaction identity (F3)

Verify that interaction identity incorporates:

- Slack user ID.
- Approval ID.
- Slack action timestamp.

Verify that:

- Identical deliveries produce identical event IDs.
- Separate approvals produce different IDs.
- Separate users produce different IDs.
- The ID remains stable across Slack retries.
- The event identity is used consistently by the durable deduplication path.

Challenge the implementation for delimiter ambiguity or unintended normalization.

### D. R4 — Refusal and authorization test matrix (F4)

Verify the new tests actually reach the intended handler and authorization branches.

Required cases:

| Condition                                                    | Expected result                  |
| ------------------------------------------------------------ | -------------------------------- |
| Wrong Slack team                                             | 403                              |
| Disallowed channel                                           | 403                              |
| Malformed payload                                            | 400                              |
| Unsupported action                                           | Appropriate non-success response |
| Non-POST request                                             | 405                              |
| Oversized body                                               | 413                              |
| Empty TeamID configuration                                   | Fail closed                      |
| Unknown Slack user                                           | Rejected                         |
| Allowlisted principal missing from this approval's approvers | Authorization refusal            |

Pay particular attention to the final case.

It must exercise `AuthorizeDecision`, not be rejected earlier by static authorization or another unrelated layer.

Challenge whether any refusal tests pass without actually executing the relevant validation.

### E. R-b — Real PostgreSQL acknowledgement timing

Verify that the acknowledgement measurement:

- Exercises the signed HTTP handler.
- Exercises the real PostgreSQL decision transaction.
- Includes durable delivery.
- Excludes asynchronous Flow execution from the synchronous request path.
- Measures actual elapsed time.
- Asserts the three-second requirement.

Do not accept a mocked database or a test that measures only signature verification.

Determine whether the evidence is adequate for the stated acceptance contract.

### F. R-c — Bounds-safe Flow parsing

Verify:

- Empty and malformed decisions cannot cause an index panic.
- All indexes are guarded.
- The non-empty UPDATE guard is effective.
- Invalid data cannot change the approval state.
- The existing API v3 contract and Flow site structure remain unchanged.

Inspect both code and negative tests.

### G. R-d — Empty TeamID fail-closed behavior

Verify:

- Empty TeamID configuration rejects ingress.
- Empty configured identity cannot accidentally match an empty request identity.
- The behavior has explicit tests.
- Future production startup wiring is required to validate this configuration before listening.

### H. R6 — Documentation accuracy (F6)

Verify:

- README correctly states that inbound Slack functionality is implemented.
- Proven, mocked, and NOT RUN capabilities are clearly distinguished.
- The approved design digest typo is corrected.
- No documentation retains the old exactly-once escalation claim.
- No documentation claims live deployment or acceptance that has not occurred.

## 5. Regression and boundary review

Do not restrict the review to the changed lines.

Inspect the relevant diff against the previously reviewed P2 commit and P1 baseline.

Verify:

- P1 approval application remains unchanged.
- `TxApproval` still enforces transactional revision checks.
- Duplicate decision delivery still converges.
- Timeout and normal decision paths do not interfere.
- No new authorization bypass exists.
- No credentials or secrets enter source, logs, reports, artifacts, or ledger entries.
- The Miniapp Studio framework remains unchanged.
- Both reference checkouts remain untouched.
- No connector-policy changes occurred.
- Business logic still uses Miniapp API v3.
- No unapproved framework or runtime primitives were introduced.
- The approved module identity is preserved.

Also inspect the scope of the remediation commit. Do not allow unrelated refactoring or silent architecture changes.

## 6. Verification

Independently reproduce all 12 applicable v7 gates using the authoritative commands.

1. `go:build`
2. `go:test`
3. `miniapp:build`
4. `miniapp:test`
5. `test:integration`
6. `signature:table`
7. `ack:latency`
8. `contract:check`
9. `admit`
10. `sdk:vendor`
11. `security:secrets`
12. `refs:untouched`

The thirteenth gate, `live:click`, remains NOT RUN.

For every gate distinguish:

- Implementer's recorded result.
- Reviewer independently reproduced result.
- Fresh versus cached execution.
- Exact evidence and exit status.

Run potentially mutating verification in disposable clones or environments. Do not modify the target tree or reference checkouts.

Do not assume that a green test suite proves the correctness of the retry state machine. Inspect the test coverage against the adversarial scenarios in section 4.

## 7. Explicitly exclude R5

R5, the runnable ingress service and production wiring, is a separate pre-live increment.

Do not require R5 to be implemented for this remediation delta review.

However, verify that:

- The current report does not claim a runnable production ingress service.
- The retry mechanism's current implementation and deployment assumptions are accurately documented.
- No live readiness is claimed prematurely.
- R5 remains explicitly required before public ingress exposure.

No URL publication, secret delivery, Slack configuration, deployment, or live Slack click is authorized.

## 8. Review disposition

Use the established Sidekick Reviewer disposition:

- APPROVE
- APPROVE WITH REMEDIATIONS
- REJECT

Assess each prior finding individually:

| Previous finding | Required outcome                                 |
| ---------------- | ------------------------------------------------ |
| F1               | R1 provenance closed                             |
| F2               | R2 retry correctness and durable recovery proven |
| F3               | R3 interaction identity corrected                |
| F4               | R4 refusal and authorization coverage complete   |
| F5               | Remains separate pre-live work                   |
| F6               | R6 documentation corrected                       |
| G1               | Owner acknowledgement independently verified     |

Also report R-b, R-c, and R-d individually.

Do not reopen the settled architecture for stylistic preferences or speculative improvements.

Do not promote optional R-a, R-e, or R-f to mandatory scope without identifying concrete evidence of a material defect.

Do not reject the implementation merely because `live:click` has not been authorized or executed.

Conversely, do not mark P2 fully completed or claim end-to-end live acceptance.

## 9. Required report

Produce a focused adversarial delta-review report containing:

1. Reviewer identity and Sidekick review record.
2. Exact target commit and worktree state.
3. Previous review disposition and findings.
4. Governing design, plan, and evidence digests.
5. R1–R4 and R6 findings, each with PASS/FAIL and exact source references.
6. R-b, R-c, and R-d assessment.
7. R2 adversarial scenario-by-scenario results.
8. Dependency provenance and clean-checkout reproducibility.
9. Regression and framework-boundary assessment.
10. Independently reproduced gate results.
11. Any newly discovered defects.
12. Explicit R5 and live-click status.
13. Final Reviewer disposition.
14. Smallest required next action.

Each finding must include severity, exact file/line references, reproduction evidence, and a concrete explanation of impact.

Distinguish demonstrated behavior from inference. Where evidence is missing, report NOT VERIFIED rather than PASS.

## 10. Decision standard

The central question is:

**Have the previous independent review findings actually been eliminated, and does the remediation implementation now satisfy the approved P2 contract without introducing new correctness, security, provenance, or governance defects?**

The strongest scrutiny must be applied to R2. Durable retry is not established merely by inserting a River job or adding a lease column. Demonstrate that accepted work survives failures and that concurrent recovery is safe.

If all required remediations pass, recommend approval of the remediation increment and proceed to the separate R5 pre-live increment.

If findings remain, specify the smallest necessary correction. Do not request a redesign.

**Begin with Sidekick Reviewer reconciliation. Conduct the read-only adversarial delta review. Finish with a recorded independent Reviewer disposition.**

**Review priority:** R2 deserves the deepest scrutiny. The key distinction is between a retry mechanism that works in a test and a durable delivery mechanism that can recover safely from real process crashes, ambiguous Slack responses, expired leases, and concurrent workers.