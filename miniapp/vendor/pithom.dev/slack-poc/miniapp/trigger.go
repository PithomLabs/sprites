package miniapp

// The Class A trigger: one Command that durably starts the proof Job.

import sdk "github.com/PithomLabs/miniapp-studio/sdk"

// StartRef is the Class A command that durably starts the proof Job.
// The Spec literal is the declared contract; StartSpec repeats it for
// host binding (execb refuses a mismatched bind).
var StartRef = sdk.Command[StartInput, string](App, "slack.proof.start",
	sdk.Spec[StartInput]{
		Permission: "slack.proof.start",
		LogicalKey: func(in StartInput) string { return "slack-proof-start:" + in.RunID },
	},
	func(w sdk.Writer, in StartInput) (string, error) {
		return sdk.Start(w, "start-proof", ProofRef, ProofInput{
			RunID: in.RunID, ChannelID: in.ChannelID, AllowPost: in.AllowPost,
		})
	},
)
