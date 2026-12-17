package miniapp

// The approval signal: a human decision bound to one exact subject
// revision. Identity is established by the caller; permission is
// revalidated here and again when the decision is applied.
//
// The delivered decision value is the composite string
// "<approval_id>|<decision>": the approval id is needed by the authorizer
// (per-approval allowlist) and by the subject binder, while Flow handlers
// cannot decode structured payloads under the straight-line subset.

import (
	"context"
	"fmt"
	"strings"
	"time"

	sdk "github.com/PithomLabs/miniapp-studio/sdk"
)

// ApprovalExpiry is the declared approval lifetime.
const ApprovalExpiry = time.Hour

// DecisionRequest is one decision as submitted by the decide command.
type DecisionRequest struct {
	ApprovalID       string `json:"approval_id"`
	Decision         string `json:"decision"`
	ExpectedRevision int64  `json:"expected_revision"`
	EventID          string `json:"event_id"`
}

// SubjectView is the evidence shown to the approver and revalidated on apply.
type SubjectView struct {
	SubjectID string `json:"subject_id"`
	Revision  int64  `json:"revision"`
	Digest    string `json:"digest"`
}

// DecisionValue is the delivered decision wire value.
func DecisionValue(approvalID, decision string) string { return approvalID + "|" + decision }

// SplitDecision parses the decision wire value.
func SplitDecision(value string) (approvalID, decision string, err error) {
	parts := strings.SplitN(value, "|", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("approval: malformed decision value")
	}
	switch parts[1] {
	case "approve", "reject", "request_changes":
	default:
		return "", "", fmt.Errorf("approval: unknown decision %q", parts[1])
	}
	return parts[0], parts[1], nil
}

// AuthorizeDecision revalidates the acting principal against the approver
// allowlist of the named approval. A mapped identity is not permission.
func AuthorizeDecision(r sdk.SignalPolicyReader, principal string, value string) error {
	if principal == "" {
		return fmt.Errorf("approval: principal required")
	}
	approvalID, _, err := SplitDecision(value)
	if err != nil {
		return err
	}
	var allowed bool
	if err := r.DB().QueryRow(context.Background(),
		`SELECT EXISTS(SELECT 1 FROM approval_approvers WHERE approval_id = $1 AND principal = $2)`,
		approvalID, principal).Scan(&allowed); err != nil {
		return fmt.Errorf("approval: authorize: %w", err)
	}
	if !allowed {
		return fmt.Errorf("approval: %s is not an approver for %s", principal, approvalID)
	}
	return nil
}

// BindApprovalSubject binds the decision to the exact subject revision the
// engine revalidates before applying.
func BindApprovalSubject(r sdk.ApprovalReader, in FlowInput) (sdk.ApprovalSubject[SubjectView], error) {
	approvalID := in.ApprovalID
	if approvalID == "" {
		return sdk.ApprovalSubject[SubjectView]{}, fmt.Errorf("approval: flow input has no approval id")
	}
	var view SubjectView
	var state string
	if err := r.DB().QueryRow(context.Background(),
		`SELECT subject_id, subject_revision, subject_digest, state FROM approval_requests WHERE approval_id = $1`,
		approvalID).Scan(&view.SubjectID, &view.Revision, &view.Digest, &state); err != nil {
		return sdk.ApprovalSubject[SubjectView]{}, fmt.Errorf("approval: bind subject: %w", err)
	}
	if state != "pending" {
		return sdk.ApprovalSubject[SubjectView]{}, fmt.Errorf("approval: %s is %s", approvalID, state)
	}
	return sdk.ApprovalSubject[SubjectView]{
		ID:       approvalID,
		Revision: uint64(view.Revision),
		View:     view,
		Lock:     sdk.ApprovalSubjectRef{Table: "approval_requests", Key: map[string]any{"approval_id": approvalID}},
	}, nil
}
