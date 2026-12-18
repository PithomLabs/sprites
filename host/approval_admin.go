package host

// Owner-controlled approval creation (O1 decision a): the operator harness
// invokes the existing approval.start command and records the approvers. It is
// never exposed as a network endpoint.

import (
	"context"
	"errors"

	"github.com/PithomLabs/sprites/miniapp"
	"github.com/jackc/pgx/v5"
)

// CreateApprovalInput is one operator-requested approval.
type CreateApprovalInput struct {
	ApprovalID string
	SubjectID  string
	Revision   int64
	Digest     string
	Risk       string
	ChannelID  string
	Approvers  []string
}

// CreateApproval invokes approval.start and records the approvers. Duplicate
// starts converge: the command's logical key is the subject, so a second call
// returns the first execution and creates no second approval. created reports
// whether this call owns the new approval.
func (e *Engine) CreateApproval(ctx context.Context, in CreateApprovalInput) (execRef string, created bool, err error) {
	if in.ApprovalID == "" || in.SubjectID == "" || in.ChannelID == "" || in.Digest == "" || in.Revision < 1 || len(in.Approvers) == 0 {
		return "", false, errors.New("host: approval id, subject, channel, digest, positive revision and at least one approver are required")
	}
	// Converge before Start: a subject already has exactly one approval (the
	// unique index is the race backstop), and execa refuses conflicting input
	// under one logical key.
	var storedRef string
	err = e.pool.QueryRow(ctx,
		`SELECT exec_ref FROM approval_requests WHERE subject_id = $1`, in.SubjectID).Scan(&storedRef)
	if err == nil {
		return storedRef, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", false, err
	}
	ref, err := e.RunStart(ctx, miniapp.StartInput{
		ApprovalID: in.ApprovalID, SubjectID: in.SubjectID, Revision: in.Revision,
		Digest: in.Digest, Risk: in.Risk, ChannelID: in.ChannelID,
	})
	if err != nil {
		return "", false, err
	}
	for _, approver := range in.Approvers {
		if _, err := e.pool.Exec(ctx,
			`INSERT INTO approval_approvers (approval_id, principal) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
			in.ApprovalID, approver); err != nil {
			return "", false, err
		}
	}
	return ref, true, nil
}
