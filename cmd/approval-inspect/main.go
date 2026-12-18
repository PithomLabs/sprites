// Command approval-inspect reports one approval's durable state (no secrets).
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/PithomLabs/sprites/host"
)

func main() {
	approvalID := flag.String("approval-id", "", "approval id (default: the newest approval)")
	wait := flag.Duration("wait", 0, "wait up to this long for a decided state")
	flag.Parse()
	cfg, err := host.ServiceConfigFromEnv()
	if err != nil {
		fmt.Fprintln(os.Stderr, "approval-inspect:", err)
		os.Exit(1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	engine, err := host.NewService(ctx, cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "approval-inspect:", err)
		os.Exit(1)
	}
	defer engine.Close()

	id := *approvalID
	if id == "" {
		if id, err = engine.NewestApprovalID(ctx); err != nil {
			fmt.Fprintln(os.Stderr, "approval-inspect:", err)
			os.Exit(1)
		}
	}
	deadline := time.Now().Add(*wait)
	for {
		st, err := engine.ApprovalStatus(ctx, id)
		if err != nil {
			fmt.Fprintln(os.Stderr, "approval-inspect:", err)
			os.Exit(1)
		}
		fmt.Printf("approval-inspect: approval_id=%s state=%s revision=%d deliveries=%d escalation=%s\n",
			st.ApprovalID, st.State, st.Revision, st.Deliveries, st.EscalationState)
		if st.State != "pending" || time.Now().After(deadline) {
			if st.State == "pending" && *wait > 0 {
				fmt.Fprintln(os.Stderr, "approval-inspect: still pending after the wait")
				os.Exit(1)
			}
			return
		}
		time.Sleep(2 * time.Second)
	}
}
