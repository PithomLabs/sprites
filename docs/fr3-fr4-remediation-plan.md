# FR-3 / FR-4 remediation plan

Intent: seq 243 (`ent_60b7de7f9b97f1bd6285ea79`) - R5.1 review disposition,
APPROVE WITH REMEDIATIONS. Governing design: `miniapp.design/v1` v7
(`art_5c7816528e8cee97edebb509`, digest `5de727e7…ac90b`). No v8: bounded
implementation fixes only.

## 1. FR-3 - approver updates

Problem: `Engine.CreateApproval` returns early when the subject already has an
approval, so later approver lists are silently ignored.

Fix: for an existing subject, run the idempotent approver upsert
(`INSERT … ON CONFLICT DO NOTHING`) against the **stored** approval id, then
return the stored execution reference; for a new subject, start and upsert as
today.

Tests (`TestCreateApprovalApproverUpdates`, integration):
1. Repeated starts preserve existing approvers.
2. New approvers are merged in.
3. Duplicate approvers (in one call or across calls) never create duplicates.
4. The approval identity (`approval_id`, `exec_ref`) and the workflow state are
   unchanged by repeats.

## 2. FR-4 - channel consistency

Simplest safe implementation: the harness has **no `-channel` override**; it
always uses the configured ingress channel (`POC_CHANNEL_ID`). As defence in
depth, `CreateApprovalInput` carries `AllowedChannel` and `CreateApproval`
refuses a request whose channel differs (or is empty) before any start.

Tests:
- `TestCreateApprovalChannelMismatch` (integration): a mismatched channel is
  refused and creates no approval row.
- The CLI test is structural: the flag is removed.

## 3. O1 governance record

Intent #243 states the Owner decision O1(a) - Owner-controlled RunStart harness,
no public approval-creation endpoint. The architect records a
`design.analysis.appended` entry documenting the mechanism and its boundaries
against that intent. Owner-only kinds (`owner.answer.recorded`) are not
appended by an agent role; if a formal Owner answer is wanted the Owner appends
it with `question_entry_id` of their choice.

## 4. Verification

- Both modules: build and offline tests.
- Engine suite on a fresh Docker PostgreSQL 18 database.
- The 12 applicable v7 gates (`live:click` stays NOT RUN).
- Fresh evidence artifact with individual verdicts.
- Independent Reviewer delta confirmation requested.

## 5. Boundaries

No framework change, no v8, no API contract change, no public approval-creation
endpoint, no URL publication, no signing-secret delivery, no Slack configuration,
no live interaction, no deployment.
