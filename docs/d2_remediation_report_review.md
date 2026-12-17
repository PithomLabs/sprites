D2 verdict: PASS. The allowlist-negative test now genuinely proves the per-approval allowlist denial.

  Why the fix is genuine

  • The test arms the fx delivery grant for approver2 in test setup only (host/engine_test.go, new grantDelivery helper using the exact op:approval.request / approval.decide tuple the
    framework checks). This carries approver2 past the framework permission layer that previously short-circuited the test.
  • It then asserts the error contains not an approver and explicitly does not contain permission denied, so the test cannot pass via the wrong layer.
  • I proved the denial text is unique: not an approver is produced only by miniapp.AuthorizeDecision (miniapp/approval.go:73) — zero occurrences anywhere in the framework. Asserting it
    proves the authorizer ran.
  • The diff is exactly one code file (host/engine_test.go, +28/−4) plus two committed review docs. No production file changed, so production authorization is byte-unchanged.

  D1, integrity, and gates

  • D1: correctly recorded as superseded — Owner verdict seq 192 chose documented acceptance, seq 194 records it, and docs/p2_report.md is untouched. No rewrite commit, as directed.
  • Evidence integrity: art_8ef4a9bf… re-hashed and matched; all 13 gate records cite commit 98531a5, the unchanged v7 plan digest, and this artifact. Lifecycle (seq 192–208) is coherent
    with no skipped steps.
  • All 12 gates reproduced PASS with fresh runs, including the full integration suite (exit 0, ~153s) with TestApprovalApplyOnce now asserting the allowlist denial, plus the P1 offline,
    manifest, and plan-digest regressions. sdk:vendor reproduced byte-identical in a disposable clone. live:click confirmed NOT RUN and fail-closed pre-network.
  • Remaining findings: none. No new blockers, no architecture reopened, nothing modified.

  Disposition: APPROVE

  I recommend closing the remediation review. The P2 remediation increment is complete and verified. Next is the separate R5 production-readiness implementation (runnable service, scheduled
  recovery, retry limits, dead-letter) with its own evidence and review — and live Slack authorization stays separate until R5 passes.
