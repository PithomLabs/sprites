// Package miniapp declares the Slack connector proof using Miniapp
// Studio API v3. It imports only the SDK: connector resolution,
// provider transport and effect execution are bound by the host.
package miniapp

import (
	sdk "github.com/PithomLabs/miniapp-studio/sdk"
)

// Verified Slack identities of the two configured connections.
const (
	BotUserID = "U0CSXSKFW6T"
	BotID     = "B0CTF546RSM"
	UserID    = "U0CNAKDLWRY"
	TeamID    = "T0CMVDPLKPZ"
)

// App is the API v3 application shell.
var App = sdk.New("slack-connector-poc")

// Provider capability references. Each is bound by the host to a
// framework-owned transport; the Miniapp never sees a credential.
var (
	BotRead  = sdk.CapabilityRef{ID: "slack.bot.read"}
	UserRead = sdk.CapabilityRef{ID: "slack.user.read"}
	BotPost  = sdk.CapabilityRef{ID: "slack.bot.message.post"}
	UserPost = sdk.CapabilityRef{ID: "slack.user.message.post"}
)

// StartInput triggers one proof run.
type StartInput struct {
	RunID     string `json:"run_id"`
	ChannelID string `json:"channel_id"`
	AllowPost bool   `json:"allow_post"`
}

// ProofInput is one proof run.
type ProofInput struct {
	RunID     string `json:"run_id"`
	ChannelID string `json:"channel_id"`
	AllowPost bool   `json:"allow_post"`
}

// StartSpec is the Class A trigger contract.
func StartSpec() sdk.Spec[StartInput] {
	return sdk.Spec[StartInput]{
		Permission: "slack.proof.start",
		LogicalKey: func(in StartInput) string { return "slack-proof-start:" + in.RunID },
	}
}

// ProofSpec is the Class B proof contract (shared by registration and
// host binding so both literals are identical by construction).
func ProofSpec() sdk.Spec[ProofInput] {
	return sdk.Spec[ProofInput]{
		Permission: "slack.proof",
		LogicalKey: func(in ProofInput) string { return "slack-proof:" + in.RunID },
		Uses:       []sdk.CapabilityRef{BotRead, UserRead, BotPost, UserPost},
		Version:    1,
	}
}

// Read capability constructors. The host binds each to one identity.
func BotReadCapability() sdk.ReadCapability[ReadReq, ReadResp] {
	return ReadCap{id: BotRead.ID}
}

func UserReadCapability() sdk.ReadCapability[ReadReq, ReadResp] {
	return ReadCap{id: UserRead.ID}
}

// Post capability constructors. The host binds each to one identity.
func BotPostCapability() sdk.Capability[PostReq, PostResp] {
	return PostCap{id: BotPost.ID}
}

func UserPostCapability() sdk.Capability[PostReq, PostResp] {
	return PostCap{id: UserPost.ID}
}

// Read declarations: side-effect-free provider reads.
func readDeclaration(ref sdk.CapabilityRef) sdk.CapabilityDeclaration {
	return sdk.CapabilityDeclaration{
		Name:         ref.ID,
		Kind:         sdk.CapabilityReadOnly,
		RequestType:  "slack.ReadReq",
		ResponseType: "slack.ReadResp",
		Idempotency: sdk.ProviderIdempotency{
			Mode:      sdk.IdempotencyNotApplicable,
			Retention: sdk.IdempotencyRetention{Kind: sdk.RetentionNotApplicable},
		},
	}
}

// Post declaration: Slack gives no effect-id idempotency, so the
// provider contract is NoProviderIdempotency and ambiguity is resolved
// by Reconcile, not by the provider. No finite framework rate limit is
// claimed: a finite limit is enforced by holding (never by waiting), so
// a shared scope across effects can starve later work into a hold loop.
// Slack's 429 is a definitive not-applied outcome handled by Classify.
func postDeclaration(ref sdk.CapabilityRef) sdk.CapabilityDeclaration {
	return sdk.CapabilityDeclaration{
		Name:         ref.ID,
		Kind:         sdk.CapabilityMutatingEffect,
		RequestType:  "slack.PostReq",
		ResponseType: "slack.PostResp",
		Idempotency: sdk.ProviderIdempotency{
			Mode:      sdk.NoProviderIdempotency,
			Retention: sdk.IdempotencyRetention{Kind: sdk.RetentionNotApplicable},
		},
	}
}

// BotReadDeclaration declares the bot read adapter.
func BotReadDeclaration() sdk.CapabilityDeclaration { return readDeclaration(BotRead) }

// UserReadDeclaration declares the user read adapter.
func UserReadDeclaration() sdk.CapabilityDeclaration { return readDeclaration(UserRead) }

// BotPostDeclaration declares the bot post adapter.
func BotPostDeclaration() sdk.CapabilityDeclaration { return postDeclaration(BotPost) }

// UserPostDeclaration declares the user post adapter.
func UserPostDeclaration() sdk.CapabilityDeclaration { return postDeclaration(UserPost) }
