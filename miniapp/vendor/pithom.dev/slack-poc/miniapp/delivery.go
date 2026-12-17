package miniapp

// Class B delivery binding. Production delivery is composed by the host
// through the Miniapp Studio worker over River; this file is the
// app-side contract of that delivery: the River envelope of one proof
// run and the K6 idempotent tick wrapper that bounds exactly one
// delivery. Admission checks it statically; no test executes it.

import (
	"context"
	"fmt"
	"time"

	"github.com/PithomLabs/miniapp-studio/kernel/minirun"
	"github.com/riverqueue/river"
)

// TickPolicy bounds one proof delivery.
var TickPolicy = minirun.TickPolicy{Lease: time.Minute, MaxDuration: 2 * time.Minute}

// TickDelivery runs one delivery function under the K6 idempotent
// runner. The host supplies the bundle, identity and delivery function;
// the Miniapp never constructs stores.
func TickDelivery(ctx context.Context, b *minirun.Bundle, tenant, tickID, actor string, fn minirun.TickFunc) ([]byte, bool, error) {
	if b == nil {
		return nil, false, fmt.Errorf("delivery bundle required")
	}
	if fn == nil {
		return nil, false, fmt.Errorf("delivery function required")
	}
	return b.Tick(ctx, tenant, "slack.proof", tickID, actor, TickPolicy, fn)
}

// ProofJobArgs is the River delivery envelope of one proof run.
type ProofJobArgs struct {
	RunID     string `json:"run_id"`
	ChannelID string `json:"channel_id"`
	AllowPost bool   `json:"allow_post"`
}

// Kind is the River job kind.
func (ProofJobArgs) Kind() string { return "slack.connector.proof" }

// InsertOpts keeps the envelope a plain River job.
func (ProofJobArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{} }

// The envelope is a River job payload; delivery itself stays framework-owned.
var _ river.JobArgs = ProofJobArgs{}
