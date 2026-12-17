package miniapp

// Class A commands: start an approval atomically and deliver one decision.

import (
	"errors"
	"fmt"

	sdk "github.com/PithomLabs/miniapp-studio/sdk"
)

// StartRef starts the Flow and writes the correlation row in ONE Writer
// transaction: both commit or neither does (the mapping is an index, the
// Flow is the truth).
var StartRef = sdk.Command[StartInput, string](App, "approval.start",
	sdk.Spec[StartInput]{
		Permission: "approval.start",
		LogicalKey: func(in StartInput) string { return "approval-start:" + in.SubjectID },
	},
	func(w sdk.Writer, in StartInput) (string, error) {
		if in.ApprovalID == "" || in.SubjectID == "" || in.ChannelID == "" || in.Digest == "" {
			return "", bad("approval_id, subject_id, channel_id and digest are required")
		}
		ref, err := sdk.Start(w, "start-approval", FlowRef, FlowInput{ApprovalID: in.ApprovalID, ChannelID: in.ChannelID, CardText: CardText(in), CardBlocks: CardBlocks(in)})
		if err != nil {
			return "", err
		}
		if _, err := w.DB().Exec(w.Context(), `INSERT INTO approval_requests
(approval_id, exec_ref, signal, subject_id, subject_revision, subject_digest, channel_id, state)
VALUES ($1, $2, $3, $4, $5, $6, $7, 'pending')`,
			in.ApprovalID, ref, ApprovalSignal, in.SubjectID, in.Revision, in.Digest, in.ChannelID); err != nil {
			return "", err
		}
		return ref, nil
	},
)

// DecideRef delivers one decision. The payload is untrusted input:
// approval_id is correlation only, the principal is authorized by the
// approval's Authorize function, and the delivery record and the event are
// written in the same transaction so a committed dedupe record can never
// lose the event.
var DecideRef = sdk.Command[DecideInput, string](App, "approval.decide",
	sdk.Spec[DecideInput]{
		Permission: "approval.decide",
		LogicalKey: func(in DecideInput) string { return "approval-decision:" + in.ApprovalID + ":" + in.EventID },
	},
	func(w sdk.Writer, in DecideInput) (string, error) {
		if in.EventID == "" {
			return "", bad("event_id is required")
		}
		switch in.Decision {
		case "approve", "reject", "request_changes":
		default:
			return "", bad("unknown decision %q", in.Decision)
		}
		var execRef string
		var revision int64
		var state string
		if err := w.DB().QueryRow(w.Context(),
			`SELECT exec_ref, subject_revision, state FROM approval_requests WHERE approval_id = $1 FOR UPDATE`,
			in.ApprovalID).Scan(&execRef, &revision, &state); err != nil {
			return "", fmt.Errorf("approval: resolve %s: %w", in.ApprovalID, err)
		}
		if state != "pending" {
			return "", bad("approval %s is %s", in.ApprovalID, state)
		}
		if in.ExpectedRevision != revision {
			return "", bad("stale decision: expected revision %d, current %d", in.ExpectedRevision, revision)
		}
		rows, err := w.DB().Exec(w.Context(),
			`INSERT INTO approval_deliveries (approval_id, event_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
			in.ApprovalID, in.EventID)
		if err != nil {
			return "", err
		}
		if rows == 0 {
			return "duplicate", nil
		}
		// Same transaction: if delivery fails, the dedupe insert rolls back
		// with it and the event is never permanently lost.
		if err := sdk.DeliverEvent(w, execRef, "deliver-decision",
			sdk.Signal[string]{Name: ApprovalSignal}, in.EventID, DecisionValue(in.ApprovalID, in.Decision)); err != nil {
			return "", err
		}
		return "delivered", nil
	},
)

// bad is a deterministic business failure (terminal).
func bad(format string, args ...any) error {
	return &sdk.BusinessError{Err: errors.New(fmt.Sprintf(format, args...))}
}

// Start is the bound start handler (same contract as the registration).
func Start(w sdk.Writer, in StartInput) (string, error) {
	if in.ApprovalID == "" || in.SubjectID == "" || in.ChannelID == "" || in.Digest == "" {
		return "", bad("approval_id, subject_id, channel_id and digest are required")
	}
	ref, err := sdk.Start(w, "start-approval", FlowRef, FlowInput{ApprovalID: in.ApprovalID, ChannelID: in.ChannelID, CardText: CardText(in), CardBlocks: CardBlocks(in)})
	if err != nil {
		return "", err
	}
	if _, err := w.DB().Exec(w.Context(), `INSERT INTO approval_requests
(approval_id, exec_ref, signal, subject_id, subject_revision, subject_digest, channel_id, state)
VALUES ($1, $2, $3, $4, $5, $6, $7, 'pending')`,
		in.ApprovalID, ref, ApprovalSignal, in.SubjectID, in.Revision, in.Digest, in.ChannelID); err != nil {
		return "", err
	}
	return ref, nil
}

// Decide is the bound decision handler (same contract as the registration).
func Decide(w sdk.Writer, in DecideInput) (string, error) {
	if in.EventID == "" {
		return "", bad("event_id is required")
	}
	switch in.Decision {
	case "approve", "reject", "request_changes":
	default:
		return "", bad("unknown decision %q", in.Decision)
	}
	var execRef string
	var revision int64
	var state string
	if err := w.DB().QueryRow(w.Context(),
		`SELECT exec_ref, subject_revision, state FROM approval_requests WHERE approval_id = $1 FOR UPDATE`,
		in.ApprovalID).Scan(&execRef, &revision, &state); err != nil {
		return "", fmt.Errorf("approval: resolve %s: %w", in.ApprovalID, err)
	}
	if state != "pending" {
		return "", bad("approval %s is %s", in.ApprovalID, state)
	}
	if in.ExpectedRevision != revision {
		return "", bad("stale decision: expected revision %d, current %d", in.ExpectedRevision, revision)
	}
	rows, err := w.DB().Exec(w.Context(),
		`INSERT INTO approval_deliveries (approval_id, event_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
		in.ApprovalID, in.EventID)
	if err != nil {
		return "", err
	}
	if rows == 0 {
		return "duplicate", nil
	}
	if err := sdk.DeliverEvent(w, execRef, "deliver-decision",
		sdk.Signal[string]{Name: ApprovalSignal}, in.EventID, DecisionValue(in.ApprovalID, in.Decision)); err != nil {
		return "", err
	}
	return "delivered", nil
}
