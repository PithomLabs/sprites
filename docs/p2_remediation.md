# Architect plan - remediation of intent #175 (P2 review findings)

## 1. Intent confirmed
You agree with the independent Reviewer's **APPROVE WITH REMEDIATIONS**. The architecture stays; the next increment is bounded to R1-R4 + R6 (plus promoted checks R-b, R-c, R-d). **R5** (runnable ingress service) is a separate pre-live increment. No URL publication, secret delivery, Slack configuration, deployment or live testing in this increment.

## 2. Design impact
- No architectural change: v7 remains the approved baseline; the remediation is an implementation commit, and all 12 applicable gates are re-run (a new commit retires prior evidence).
- One **artifact-level overclaim** surfaced: AC14 says "exactly one escalation card, even across retries". With at-least-once delivery (the Owner-directed fix), a Slack-accepted post whose response is lost can duplicate. I flag it for a decision: either a v8 artifact correction to "at-least-once with durable retries, duplicates possible only after a lost acknowledgement", or documented acceptance in the report. I do not silently keep an overclaim.

## 3. Work packages (R1 first, then one bounded commit)

**R1 - dependency provenance (must precede re-vendoring)**
- Review and commit the outstanding `slack-poc` changes (Blocks extension, skill updates, scripts, docs) in that repository.
- Record the resulting `slack-poc` commit as the provenance of the vendored bytes (implementation progress note + evidence header).
- Re-vendor both approvals modules; `sdk:vendor` must pass with a clean `slack-poc` tree.

**R2 - escalation delivery reliability (F2)**
- Durable delivery state instead of claim-before-post: a row with `state` (`pending`/`posted`), a lease/claim guard, `posted_ts` on success.
- On post failure the claim is released (row deleted or reset to pending) so a retry re-posts; concurrent callers are serialized (`FOR UPDATE SKIP LOCKED` or lease).
- Documented guarantee: **at-least-once**, with the duplicate window honestly stated (Slack accepted but response lost). No external exactly-once claim.
- Tests: failing double (first post 500, then ok) proves the retry posts; two concurrent calls post once; the success-path retry still posts once.

**R3 - interaction identity (F3)**
- `eventID = "slack:" + user + ":" + approval + ":" + action_ts`; comment and test assertion updated; duplicates still converge.

**R4 - refusal test matrix (F4)**
- Handler table: wrong team 403, disallowed channel 403, malformed payload 400, oversized body 413, non-POST 405.
- Engine case: an allowlisted principal holding `approval.decide` but absent from `approval_approvers` for that approval is refused by `AuthorizeDecision` (not by static authz).

**R6 - documentation (F6)**
- README refreshed for P2/v7 (inbound ingress is implemented; correct proven/mocked/NOT RUN sections), and the digest typo corrected (`…d0cc72e8…` → `…d0dc72e8…`).

**R-b - real-DB ack measurement**: assert the signed `ServeHTTP` elapsed time under the engine path is within the 3 s budget.

**R-c - bounds-safe Flow parse**: `parts[len(parts)-1]` plus a non-empty guard in the apply UPDATE; no site/uses change.

**R-d - fail closed on empty `TeamID`**: the handler refuses every request when the team identity is unconfigured; the future service validates at startup.

## 4. Verification
- Re-run all 12 applicable gates on the remediation commit; `live:click` stays **NOT RUN** until R5 and the live authorizations exist.
- New evidence artifact carrying commit, design/plan digests, both approved plan digests, `slack-poc` provenance commit, skill manifest digest, reference HEADs/tree digests, and per-gate output.
- Record the implementation lifecycle and request an independent **Reviewer delta review**. No self-approval.

## 5. Owner actions requested
1. **G1**: explicitly acknowledge the module rename `github.com/PithomLabs/sprites` on the record (`owner.answer.recorded` or an intent line).
2. Decide on the AC14 wording (v8 correction vs documented acceptance).
3. Decide whether R-a (map terminal business refusals to non-retryable responses), R-e (terminal expired state) and R-f (dead code) are left for maintenance, as the review suggests.

## 6. What I need
Confirm this plan, then switch me out of Plan mode so I can record the analysis/progress, commit `slack-poc` (R1), implement R2-R4/R6/R-b/c/d, re-run the 12 gates, record the lifecycle and request the Reviewer delta review.
