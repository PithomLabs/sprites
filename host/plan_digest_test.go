package host

// The approved P1 plan document is part of the implementation: this test
// fails if docs/plan_2way_p1.md is edited after Owner approval.

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"testing"
)

// approvedP1PlanSHA256 is the digest the Owner approved (intent seq 140).
const approvedP1PlanSHA256 = "77c21ee279f86567266101f5dd58e517d0dc72e8d2ac81109399ec50d12cd282"

func TestApprovedPlanDigest(t *testing.T) {
	raw, err := os.ReadFile("../docs/plan_2way_p1.md")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	if got := hex.EncodeToString(sum[:]); got != approvedP1PlanSHA256 {
		t.Fatalf("docs/plan_2way_p1.md sha256 = %s, want the approved %s (the plan changed after approval)", got, approvedP1PlanSHA256)
	}
}
