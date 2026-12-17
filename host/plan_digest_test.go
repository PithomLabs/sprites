package host

// The approved plan documents are part of the implementation: these tests fail
// if either is edited after Owner approval.

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"testing"
)

const (
	// approvedP1PlanSHA256 is the digest the Owner approved (intent seq 140).
	approvedP1PlanSHA256 = "77c21ee279f86567266101f5dd58e517d0dc72e8d2ac81109399ec50d12cd282"
	// approvedR5PlanSHA256 is the digest the Owner approved (intent seq 210).
	approvedR5PlanSHA256 = "032e4400f859e6d47f4e40c3c5839becb967379c25822721c8374372a7908466"
	// approvedR5ImplementationPlanSHA256 is the digest the Owner approved.
	approvedR5ImplementationPlanSHA256 = "8a5700a9d8579e6fcb3b41ea0983879072ab234257563cecfaf714de1657feb5"
)

func checkFileDigest(t *testing.T, path, want string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	if got := hex.EncodeToString(sum[:]); got != want {
		t.Fatalf("%s sha256 = %s, want the approved %s (the document changed after approval)", path, got, want)
	}
}

func TestApprovedPlanDigest(t *testing.T) {
	checkFileDigest(t, "../docs/plan_2way_p1.md", approvedP1PlanSHA256)
}

func TestApprovedR5PlanDigest(t *testing.T) {
	checkFileDigest(t, "../docs/r5_plan.md", approvedR5PlanSHA256)
}

func TestApprovedR5ImplementationPlanDigest(t *testing.T) {
	checkFileDigest(t, "../docs/r5_implementation_plan.md", approvedR5ImplementationPlanSHA256)
}
