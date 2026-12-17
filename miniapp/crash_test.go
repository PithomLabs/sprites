package miniapp

// Crash-boundary test for the Class D delivery binding: a restarted process
// (a fresh Bundle over the same stores) must return the recorded tick result
// instead of executing the delivery a second time.

import (
	"context"
	"testing"
	"time"

	"github.com/PithomLabs/miniapp-studio/kernel/authz"
	"github.com/PithomLabs/miniapp-studio/kernel/minirun"
)

func TestTickSurvivesRestart(t *testing.T) {
	stores := minirun.MemoryStores()
	perm := minirun.TickPermission("actor", "tenant-poc", "slack.proof", "tick-1")
	stores.Authz = authz.NewStaticPolicy([]authz.Grant{
		{Subject: perm.Subject, Object: perm.Object, Operation: perm.Operation},
	})
	pol := minirun.TickPolicy{Lease: time.Minute, MaxDuration: time.Minute}
	executions := 0
	deliver := func(minirun.HandlerCtx) ([]byte, error) {
		executions++
		return []byte(`"applied"`), nil
	}

	first := minirun.OpenStores(stores)
	result, duplicate, err := first.Tick(context.Background(), "tenant-poc", "slack.proof", "tick-1", "actor", pol, deliver)
	if err != nil || duplicate {
		t.Fatalf("first tick: result=%s duplicate=%v err=%v", result, duplicate, err)
	}

	// Restart: a new process-level bundle over the same durable stores.
	restarted := minirun.OpenStores(stores)
	replayed, duplicate, err := restarted.Tick(context.Background(), "tenant-poc", "slack.proof", "tick-1", "actor", pol, deliver)
	if err != nil || !duplicate {
		t.Fatalf("restart tick: result=%s duplicate=%v err=%v", replayed, duplicate, err)
	}
	if executions != 1 {
		t.Fatalf("delivery executed %d times across restart, want 1", executions)
	}
	if string(replayed) != string(result) {
		t.Fatalf("replayed result %s != recorded %s", replayed, result)
	}
}
