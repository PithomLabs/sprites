// Command approval-create is the Owner-controlled RunStart harness: it creates
// one approval through the same approval.start command the service uses. It is
// an operator CLI, never a network endpoint, and requires explicit -confirm.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/PithomLabs/sprites/host"
)

type multiFlag []string

func (m *multiFlag) String() string { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error {
	*m = append(*m, v)
	return nil
}

func main() {
	if err := run(); err != nil {
		slog.Error("approval-create", "err", err)
		os.Exit(1)
	}
}

func run() error {
	var approvers multiFlag
	approvalID := flag.String("approval-id", "", "opaque approval id (required)")
	subject := flag.String("subject", "", "approval subject id (required)")
	revision := flag.Int64("revision", 0, "subject revision (required, positive)")
	digest := flag.String("digest", "", "subject sha256 hex digest (required)")
	risk := flag.String("risk", "unspecified", "risk label shown on the card")
	channel := flag.String("channel", "", "Slack channel id (default POC_CHANNEL_ID)")
	confirm := flag.Bool("confirm", false, "explicit Owner/operator confirmation")
	flag.Var(&approvers, "approver", "approver principal (repeatable, required)")
	flag.Parse()

	if !*confirm {
		return errors.New("approval-create: pass -confirm to create an approval (explicit operator invocation)")
	}
	cfg, err := host.ServiceConfigFromEnv()
	if err != nil {
		return err
	}
	ch := *channel
	if ch == "" {
		ch = cfg.ChannelID
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	engine, err := host.NewService(ctx, cfg)
	if err != nil {
		return err
	}
	defer engine.Close()
	ref, created, err := engine.CreateApproval(ctx, host.CreateApprovalInput{
		ApprovalID: *approvalID, SubjectID: *subject, Revision: *revision,
		Digest: *digest, Risk: *risk, ChannelID: ch, Approvers: approvers,
	})
	if err != nil {
		return err
	}
	if created {
		fmt.Printf("approval-create: created approval_id=%s exec_ref=%s approvers=%d\n", *approvalID, ref, len(approvers))
	} else {
		fmt.Printf("approval-create: already started approval_id=%s exec_ref=%s (no duplicate created)\n", *approvalID, ref)
	}
	return nil
}
