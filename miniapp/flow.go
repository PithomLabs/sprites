package miniapp

// The durable approval Flow: post the card, wait for the decision, apply it
// atomically, post the final state. Flow handlers are straight-line plus
// `if err != nil` returns (flowtranslate). The subject view and the card are
// built by the start command, because a Flow cannot read the database outside
// a declared verb.

import (
	"encoding/json"
	"fmt"
	"strings"

	sdk "github.com/PithomLabs/miniapp-studio/sdk"
	slackpoc "pithom.dev/slack-poc/miniapp"
)

// ApprovalSignal is the declared approval signal.
var ApprovalSignal = sdk.Approval[FlowInput, string, SubjectView]("approval.decision",
	sdk.RequirePermission("approval.decide"),
	sdk.Expires(ApprovalExpiry),
	sdk.Authorize(AuthorizeDecision),
	sdk.BindTo(BindApprovalSubject),
)

// slackPost is the pinned capability id of the Slack post (the translator
// requires a literal in the registered handler's file).
var slackPost = sdk.CapabilityRef{ID: "slack.bot.message.post"}

// FlowRef is the Class D approval workflow. The inline handler is the
// declared site contract admission checks; RunFlow is the identical bound
// handler.
var FlowRef = sdk.Flow[FlowInput, string](App, "approval.request",
	sdk.Spec[FlowInput]{
		Permission: "approval.request",
		LogicalKey: func(in FlowInput) string { return "approval-flow:" + in.ApprovalID },
		Uses:       []sdk.CapabilityRef{slackPost},
		Version:    1,
	},
	sdk.WithSignals("approval.decision"),
	func(ctx sdk.Run, in FlowInput) (string, error) {
		_, err := sdk.Effect(ctx, "post-card", slackPost, slackpoc.PostReq{
			Channel: in.ChannelID, Text: in.CardText, Blocks: in.CardBlocks,
		})
		if err != nil {
			return "", err
		}
		raw, err := sdk.Wait(ctx, "await-decision", sdk.Signal[string]{Name: "approval.decision"})
		if err != nil {
			return "", err
		}
		parts := strings.Split(strings.ReplaceAll(string(raw.([]byte)), "\"", ""), "|")
		decision := parts[len(parts)-1]
		state, err := sdk.TxApprovalAs(ctx, "apply-decision", "approval.decision", func(w sdk.Writer) (string, error) {
			newState := map[string]string{"approve": "approved", "reject": "rejected", "request_changes": "changes_requested"}[decision]
			_, err := w.DB().Exec(w.Context(),
				`UPDATE approval_requests SET state = $2, subject_revision = subject_revision + 1, updated_at = now()
WHERE approval_id = $1 AND state = 'pending' AND $2 <> ''`, in.ApprovalID, newState)
			if err != nil {
				return "", err
			}
			return newState, nil
		})
		if err != nil {
			return "", err
		}
		_, err = sdk.Effect(ctx, "post-final", slackPost, slackpoc.PostReq{
			Channel: in.ChannelID, Text: "Approval " + in.ApprovalID + ": " + state,
		})
		if err != nil {
			return "", err
		}
		return state, nil
	},
)

// RunFlow is the bound implementation of the Flow handler.
func RunFlow(ctx sdk.Run, in FlowInput) (string, error) {
	_, err := sdk.Effect(ctx, "post-card", slackPost, slackpoc.PostReq{
		Channel: in.ChannelID, Text: in.CardText, Blocks: in.CardBlocks,
	})
	if err != nil {
		return "", err
	}
	raw, err := sdk.Wait(ctx, "await-decision", sdk.Signal[string]{Name: "approval.decision"})
	if err != nil {
		return "", err
	}
	parts := strings.Split(strings.ReplaceAll(string(raw.([]byte)), "\"", ""), "|")
	decision := parts[len(parts)-1]
	state, err := sdk.TxApprovalAs(ctx, "apply-decision", "approval.decision", func(w sdk.Writer) (string, error) {
		newState := map[string]string{"approve": "approved", "reject": "rejected", "request_changes": "changes_requested"}[decision]
		_, err := w.DB().Exec(w.Context(),
			`UPDATE approval_requests SET state = $2, subject_revision = subject_revision + 1, updated_at = now()
WHERE approval_id = $1 AND state = 'pending' AND $2 <> ''`, in.ApprovalID, newState)
		if err != nil {
			return "", err
		}
		return newState, nil
	})
	if err != nil {
		return "", err
	}
	_, err = sdk.Effect(ctx, "post-final", slackPost, slackpoc.PostReq{
		Channel: in.ChannelID, Text: "Approval " + in.ApprovalID + ": " + state,
	})
	if err != nil {
		return "", err
	}
	return state, nil
}

// CardText is the card's notification fallback text.
func CardText(in StartInput) string {
	return fmt.Sprintf("Approval requested: %s (revision %d, risk %s)", in.SubjectID, in.Revision, in.Risk)
}

// CardBlocks is the Block Kit card. Button values carry ONLY the opaque
// approval id - never an execution reference, tenant or signal.
func CardBlocks(in StartInput) json.RawMessage {
	blocks := []map[string]any{
		{"type": "section", "text": map[string]any{"type": "mrkdwn", "text": fmt.Sprintf(
			"*Approval requested*\nSubject: `%s`\nRevision: %d\nRisk: %s\nDigest: `%s`\nApproval: `%s`",
			in.SubjectID, in.Revision, in.Risk, in.Digest, in.ApprovalID)}},
		{"type": "actions", "block_id": "approval-actions", "elements": []map[string]any{
			{"type": "button", "action_id": "approve", "style": "primary",
				"text": map[string]any{"type": "plain_text", "text": "Approve"}, "value": in.ApprovalID},
			{"type": "button", "action_id": "reject", "style": "danger",
				"text": map[string]any{"type": "plain_text", "text": "Reject"}, "value": in.ApprovalID},
			{"type": "button", "action_id": "request_changes",
				"text": map[string]any{"type": "plain_text", "text": "Request changes"}, "value": in.ApprovalID},
		}},
	}
	raw, _ := json.Marshal(blocks)
	return raw
}
