package miniapp

// Offline tests: registration contract, pinned capability identity, the card's
// opaque-id rule and the decision wire format. No network, no database.

import (
	"encoding/json"
	"strings"
	"testing"

	sdk "github.com/PithomLabs/miniapp-studio/sdk"
)

func TestRegistrations(t *testing.T) {
	byName := map[string]sdk.Registration{}
	for _, op := range App.Operations() {
		byName[op.Name] = op
	}
	start, ok := byName["approval.start"]
	if !ok {
		t.Fatal("missing approval.start")
	}
	if start.Kind != sdk.OpCommand || start.Permission != "approval.start" || !start.Keyed {
		t.Errorf("start = %+v", start)
	}
	decide, ok := byName["approval.decide"]
	if !ok {
		t.Fatal("missing approval.decide")
	}
	if decide.Kind != sdk.OpCommand || decide.Permission != "approval.decide" || !decide.Keyed {
		t.Errorf("decide = %+v", decide)
	}
	flow, ok := byName["approval.request"]
	if !ok {
		t.Fatal("missing approval.request")
	}
	if flow.Kind != sdk.OpFlow || flow.Permission != "approval.request" || flow.Version != 1 || !flow.Keyed {
		t.Errorf("flow = %+v", flow)
	}
	if len(flow.Uses) != 1 || flow.Uses[0].ID != "slack.bot.message.post" {
		t.Errorf("flow uses = %v", flow.Uses)
	}
	if len(flow.Signals) != 1 || flow.Signals[0] != "approval.decision" {
		t.Errorf("flow signals = %v", flow.Signals)
	}
}

func TestPinnedCapabilityIdentity(t *testing.T) {
	// The translator needs the literal in flow.go; the host binds the adapter
	// from the connector POC. They must name the same capability.
	if slackPost.ID != SlackBotPost.ID {
		t.Fatalf("pinned %q != adapter %q", slackPost.ID, SlackBotPost.ID)
	}
	if ApprovalSignal != "approval.decision" {
		t.Fatalf("approval signal = %q", ApprovalSignal)
	}
}

func TestCardBlocksCarryOnlyApprovalID(t *testing.T) {
	in := StartInput{ApprovalID: "apr-1", SubjectID: "subj-1", Revision: 7, Digest: "abcdef", Risk: "medium"}
	raw := CardBlocks(in)
	var blocks []map[string]any
	if err := json.Unmarshal(raw, &blocks); err != nil {
		t.Fatal(err)
	}
	if len(blocks) != 2 {
		t.Fatalf("blocks = %d", len(blocks))
	}
	elements, ok := blocks[1]["elements"].([]any)
	if !ok || len(elements) != 3 {
		t.Fatalf("actions = %v", blocks[1])
	}
	for _, e := range elements {
		btn := e.(map[string]any)
		if btn["value"] != "apr-1" {
			t.Errorf("button %v value = %v, want only the approval id", btn["action_id"], btn["value"])
		}
	}
	text := strings.ToLower(string(raw))
	for _, forbidden := range []string{"exec_ref", "v1:", "tenant", "signal"} {
		if strings.Contains(text, forbidden) {
			t.Errorf("card leaks %q", forbidden)
		}
	}
	for _, shown := range []string{"subj-1", "abcdef", "medium"} {
		if !strings.Contains(string(raw), shown) {
			t.Errorf("card must show %q", shown)
		}
	}
}

func TestDecisionWire(t *testing.T) {
	value := DecisionValue("apr-1", "approve")
	id, dec, err := SplitDecision(value)
	if err != nil || id != "apr-1" || dec != "approve" {
		t.Fatalf("split = %q %q %v", id, dec, err)
	}
	for _, badValue := range []string{"", "no-separator", "apr-1|", "|approve", "apr-1|explode"} {
		if _, _, err := SplitDecision(badValue); err == nil {
			t.Errorf("%q accepted", badValue)
		}
	}
}

func TestMemoryDeliveryStore(t *testing.T) {
	if MemoryDeliveryStore() == nil {
		t.Fatal("nil memory delivery store")
	}
}
