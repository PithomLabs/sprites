package host

// Owner-controlled approval creation (O1 decision a): the operator harness
// invokes the existing approval.start command and records the approvers. It is
// never exposed as a network endpoint.

import (
	"context"
	"errors"
	"fmt"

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
	// AllowedChannel is the configured ingress channel. A request for any
	// other channel (or an empty one) is refused before an approval exists,
	// so ingress can never reject an approval this harness created.
	AllowedChannel string
	Approvers      []string
}

// CreateApproval invokes approval.start and records the approvers. Duplicate
// starts converge: the command's logical key is the subject, so a second call
// returns the first execution and creates no second approval. Approvers are
// merged idempotently on every call; approval identity and workflow state are
// never changed by a repeat. created reports whether this call owns the new
// approval.
func (e *Engine) CreateApproval(ctx context.Context, in CreateApprovalInput) (execRef string, created bool, err error) {
	if in.ApprovalID == "" || in.SubjectID == "" || in.ChannelID == "" || in.Digest == "" || in.Revision < 1 || len(in.Approvers) == 0 {
		return "", false, errors.New("host: approval id, subject, channel, digest, positive revision and at least one approver are required")
	}
	if in.AllowedChannel == "" {
		return "", false, errors.New("host: the configured ingress channel is required")
	}
	if in.ChannelID != in.AllowedChannel {
		return "", false, fmt.Errorf("host: channel %q is not the configured ingress channel %q", in.ChannelID, in.AllowedChannel)
	}

	// Converge before Start: a subject already has exactly one approval (the
	// unique index is the race backstop), and execa refuses conflicting input
	// under one logical key.
	var storedID, storedRef string
	err = e.pool.QueryRow(ctx,
		`SELECT approval_id, exec_ref FROM approval_requests WHERE subject_id = $1`, in.SubjectID).Scan(&storedID, &storedRef)
	if err == nil {
		if err := e.addApprovers(ctx, storedID, in.Approvers); err != nil {
			return "", false, err
		}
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
	if err := e.addApprovers(ctx, in.ApprovalID, in.Approvers); err != nil {
		return "", false, err
	}
	return ref, true, nil
}

// addApprovers merges approvers idempotently in one transaction: the primary
// key (approval_id, principal) prevents duplicates, and an existing approver
// is never removed.
func (e *Engine) addApprovers(ctx context.Context, approvalID string, approvers []string) error {
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for _, approver := range approvers {
		if approver == "" {
			return errors.New("host: empty approver")
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO approval_approvers (approval_id, principal) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
			approvalID, approver); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// ApprovalStatus is one approval's durable state (no secrets).
type ApprovalStatus struct {
	ApprovalID      string
	State           string
	Revision        int64
	Deliveries      int
	EscalationState string
}

// NewestApprovalID returns the most recently created approval id.
func (e *Engine) NewestApprovalID(ctx context.Context) (string, error) {
	var id string
	err := e.pool.QueryRow(ctx, `SELECT approval_id FROM approval_requests ORDER BY created_at DESC LIMIT 1`).Scan(&id)
	return id, err
}

// ApprovalStatus reads the approval, its delivery count and its escalation state.
func (e *Engine) ApprovalStatus(ctx context.Context, approvalID string) (ApprovalStatus, error) {
	st := ApprovalStatus{ApprovalID: approvalID}
	if err := e.pool.QueryRow(ctx,
		`SELECT state, subject_revision FROM approval_requests WHERE approval_id = $1`, approvalID).
		Scan(&st.State, &st.Revision); err != nil {
		return ApprovalStatus{}, err
	}
	if err := e.pool.QueryRow(ctx,
		`SELECT count(*) FROM approval_deliveries WHERE approval_id = $1`, approvalID).Scan(&st.Deliveries); err != nil {
		return ApprovalStatus{}, err
	}
	_ = e.pool.QueryRow(ctx,
		`SELECT state FROM approval_escalations WHERE approval_id = $1 ORDER BY revision DESC LIMIT 1`, approvalID).
		Scan(&st.EscalationState)
	return st, nil
}
