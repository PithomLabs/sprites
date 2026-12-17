// Package miniapp declares the P1 Slack approval workflow with Miniapp
// Studio API v3. It imports only the SDK and the durable contract package:
// connector resolution, provider transport and effect execution are bound
// by the host.
package miniapp

import (
	"encoding/json"

	sdk "github.com/PithomLabs/miniapp-studio/sdk"
	slackpoc "pithom.dev/slack-poc/miniapp"
)

// App is the API v3 application shell.
var App = sdk.New("slack-approvals")

// SlackBotPost is the Slack Bot post capability reused from the connector
// POC. The id is the contract; the host binds the adapter and transport.
var SlackBotPost = slackpoc.BotPost

// StartInput starts one approval.
type StartInput struct {
	ApprovalID string `json:"approval_id"`
	SubjectID  string `json:"subject_id"`
	Revision   int64  `json:"revision"`
	Digest     string `json:"digest"`
	Risk       string `json:"risk"`
	ChannelID  string `json:"channel_id"`
}

// DecideInput delivers one decision.
type DecideInput struct {
	ApprovalID       string `json:"approval_id"`
	Decision         string `json:"decision"`
	ExpectedRevision int64  `json:"expected_revision"`
	EventID          string `json:"event_id"`
}

// FlowInput is the Flow's input: correlation plus the card built at start
// time (Flow handlers cannot read the database or marshal outside a verb).
type FlowInput struct {
	ApprovalID string          `json:"approval_id"`
	ChannelID  string          `json:"channel_id"`
	CardText   string          `json:"card_text"`
	CardBlocks json.RawMessage `json:"card_blocks"`
}

// StartSpec is the Class A trigger contract.
func StartSpec() sdk.Spec[StartInput] {
	return sdk.Spec[StartInput]{
		Permission: "approval.start",
		LogicalKey: func(in StartInput) string { return "approval-start:" + in.SubjectID },
	}
}

// DecideSpec is the Class A decision contract.
func DecideSpec() sdk.Spec[DecideInput] {
	return sdk.Spec[DecideInput]{
		Permission: "approval.decide",
		LogicalKey: func(in DecideInput) string { return "approval-decision:" + in.ApprovalID + ":" + in.EventID },
	}
}

// FlowSpec is the Class D approval workflow contract.
func FlowSpec() sdk.Spec[FlowInput] {
	return sdk.Spec[FlowInput]{
		Permission: "approval.request",
		LogicalKey: func(in FlowInput) string { return "approval-flow:" + in.ApprovalID },
		Uses:       []sdk.CapabilityRef{SlackBotPost},
		Version:    1,
	}
}
