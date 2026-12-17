package host

// Offline host tests: the embedded Flow manifest must be exactly what the
// translator derives from miniapp/flow.go (the framework's fidelity rule).

import (
	"os"
	"testing"

	"github.com/PithomLabs/miniapp-studio/flowtranslate"
)

func TestApprovalFlowManifestFidelity(t *testing.T) {
	raw, err := os.ReadFile("../miniapp/flow.go")
	if err != nil {
		t.Fatal(err)
	}
	manifests, err := flowtranslate.TranslateSource("flow.go", string(raw))
	if err != nil {
		t.Fatal(err)
	}
	var derived *flowtranslate.Manifest
	for i := range manifests {
		if manifests[i].Flow == "approval.request" {
			derived = &manifests[i]
		}
	}
	if derived == nil {
		t.Fatal("approval.request manifest not derived")
	}
	pinned := ApprovalFlowManifest()
	if derived.Fingerprint != pinned.Fingerprint {
		t.Fatalf("fingerprint %s != pinned %s", derived.Fingerprint, pinned.Fingerprint)
	}
	if len(derived.Sites) != len(pinned.Sites) {
		t.Fatalf("sites %v != pinned %v", derived.Sites, pinned.Sites)
	}
	for i := range pinned.Sites {
		if derived.Sites[i] != pinned.Sites[i] {
			t.Fatalf("site %d = %+v, pinned %+v", i, derived.Sites[i], pinned.Sites[i])
		}
	}
}
