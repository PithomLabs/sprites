package miniapp

// The proof workflow: a Class A trigger that durably starts one Class B
// Job. The Job asserts both identities, the authorized reads, the
// documented search asymmetry and, when allowed, one bot post and one
// user post with authorship read-back. Every provider access goes
// through a declared capability verb (Load/Effect) written directly in
// the registered handler so admission derives the exact site contract.
//
// Registration and binding are separate in API v3: the literal in the
// registration is the declared contract admission checks; Proof is the
// identical handler the host binds. Both are pinned to one expected
// site list by the offline tests.

import (
	"encoding/json"
	"errors"
	"fmt"

	sdk "github.com/PithomLabs/miniapp-studio/sdk"
)

// Start durably starts one proof Job from the Class A command.
func Start(w sdk.Writer, in StartInput) (string, error) {
	return sdk.Start(w, "start-proof", ProofRef, ProofInput{
		RunID: in.RunID, ChannelID: in.ChannelID, AllowPost: in.AllowPost,
	})
}

// Proof is the Class B proof handler (the bound implementation).
func Proof(ctx sdk.Task, in ProofInput) error {
	if in.RunID == "" || in.ChannelID == "" {
		return business("run_id and channel_id are required")
	}

	botAuth, err := sdk.LoadAs(ctx, "bot.identity", func(r sdk.LoadReader) (ReadResp, error) {
		return readResp(r, BotRead, ReadReq{Op: OpAuthTest})
	})
	if err != nil {
		return err
	}
	if err := assertBotAuth(botAuth); err != nil {
		return err
	}

	userAuth, err := sdk.LoadAs(ctx, "user.identity", func(r sdk.LoadReader) (ReadResp, error) {
		return readResp(r, UserRead, ReadReq{Op: OpAuthTest})
	})
	if err != nil {
		return err
	}
	if err := assertUserAuth(userAuth); err != nil {
		return err
	}

	channels, err := sdk.LoadAs(ctx, "bot.channels", func(r sdk.LoadReader) (ReadResp, error) {
		return readResp(r, BotRead, ReadReq{Op: OpChannels, Limit: 200})
	})
	if err != nil {
		return err
	}
	if err := assertOK("bot.channels", channels); err != nil {
		return err
	}

	history, err := sdk.LoadAs(ctx, "user.history", func(r sdk.LoadReader) (ReadResp, error) {
		return readResp(r, UserRead, ReadReq{Op: OpHistory, Channel: in.ChannelID, Limit: 5})
	})
	if err != nil {
		return err
	}
	if err := assertOK("user.history", history); err != nil {
		return err
	}

	search, err := sdk.LoadAs(ctx, "user.search", func(r sdk.LoadReader) (ReadResp, error) {
		return readResp(r, UserRead, ReadReq{Op: OpSearch, Query: "hello", Limit: 1})
	})
	if err != nil {
		return err
	}
	if err := assertOK("user.search", search); err != nil {
		return err
	}

	denied, err := sdk.LoadAs(ctx, "bot.search.denied", func(r sdk.LoadReader) (ReadResp, error) {
		return readResp(r, BotRead, ReadReq{Op: OpSearch, Query: "hello", Limit: 1})
	})
	if err != nil {
		return err
	}
	if err := assertBotSearchDenied(denied); err != nil {
		return err
	}

	if !in.AllowPost {
		return nil
	}

	botRaw, err := sdk.Effect(ctx, "bot.post", BotPost, PostReq{Channel: in.ChannelID, Text: Marker(in.RunID, "bot")})
	if err != nil {
		return err
	}
	botPost, err := postResult("bot.post", botRaw)
	if err != nil {
		return err
	}
	botConfirm, err := sdk.LoadAs(ctx, "bot.confirm", func(r sdk.LoadReader) (ReadResp, error) {
		return readResp(r, BotRead, ReadReq{Op: OpHistory, Channel: in.ChannelID, Limit: 50})
	})
	if err != nil {
		return err
	}
	if err := confirmMessage("bot.confirm", botConfirm, botPost.TS, BotUserID, BotID); err != nil {
		return err
	}

	userRaw, err := sdk.Effect(ctx, "user.post", UserPost, PostReq{Channel: in.ChannelID, Text: Marker(in.RunID, "user")})
	if err != nil {
		return err
	}
	userPost, err := postResult("user.post", userRaw)
	if err != nil {
		return err
	}
	userConfirm, err := sdk.LoadAs(ctx, "user.confirm", func(r sdk.LoadReader) (ReadResp, error) {
		return readResp(r, UserRead, ReadReq{Op: OpHistory, Channel: in.ChannelID, Limit: 50})
	})
	if err != nil {
		return err
	}
	return confirmMessage("user.confirm", userConfirm, userPost.TS, UserID, "")
}

// readResp converts one generic read result to its typed form.
func readResp(r sdk.LoadReader, cap sdk.CapabilityRef, req ReadReq) (ReadResp, error) {
	v, err := r.Read(cap, req)
	if err != nil {
		return ReadResp{}, err
	}
	resp, ok := v.(ReadResp)
	if !ok {
		return ReadResp{}, fmt.Errorf("read %s: unexpected result %T", cap.ID, v)
	}
	return resp, nil
}

// postResult converts one generic effect result to its typed form. The
// durable Effect journal returns recorded values as JSON, so a replayed
// result arrives erased; decode both shapes the same way.
func postResult(site string, raw any) (PostResp, error) {
	if resp, ok := raw.(PostResp); ok {
		return resp, nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return PostResp{}, business("%s: effect result not decodable: %v", site, err)
	}
	var resp PostResp
	if err := json.Unmarshal(encoded, &resp); err != nil {
		return PostResp{}, business("%s: effect result is not a post response: %v", site, err)
	}
	return resp, nil
}

func assertBotAuth(r ReadResp) error {
	info, err := r.Auth()
	if err != nil {
		return err
	}
	if info.UserID != BotUserID || info.BotID != BotID || info.TeamID != TeamID {
		return business("bot identity mismatch: got user=%s bot=%s team=%s", info.UserID, info.BotID, info.TeamID)
	}
	return nil
}

func assertUserAuth(r ReadResp) error {
	info, err := r.Auth()
	if err != nil {
		return err
	}
	if info.UserID != UserID || info.BotID != "" || info.TeamID != TeamID {
		return business("user identity mismatch: got user=%s bot=%s team=%s", info.UserID, info.BotID, info.TeamID)
	}
	return nil
}

func assertOK(site string, r ReadResp) error {
	if !r.OK {
		return business("%s failed: %s", site, r.Error)
	}
	return nil
}

func assertBotSearchDenied(r ReadResp) error {
	if r.OK || r.Error != "not_allowed_token_type" {
		return business("bot search: expected not_allowed_token_type, got ok=%v error=%q", r.OK, r.Error)
	}
	return nil
}

// confirmMessage asserts a posted message exists in history with the
// expected author identity.
func confirmMessage(site string, history ReadResp, ts, wantUser, wantBot string) error {
	if ts == "" {
		return business("%s: post returned no ts", site)
	}
	page, err := history.Messages()
	if err != nil {
		return err
	}
	for _, m := range page.Messages {
		if m.TS != ts {
			continue
		}
		// Assert the identity field that matters. Slack may attach extra
		// metadata (for example a bot_id on an app-user message); an empty
		// wantBot means "author identity only", never "no bot_id".
		if m.User != wantUser || (wantBot != "" && m.BotID != wantBot) {
			return business("%s: message %s authored by user=%s bot=%s, want user=%s bot=%s", site, ts, m.User, m.BotID, wantUser, wantBot)
		}
		return nil
	}
	return business("%s: message %s not found in channel history", site, ts)
}

// Marker is the unique, identifiable text of one proof message.
func Marker(runID, who string) string {
	return fmt.Sprintf("[poc:%s] %s hello", runID, who)
}

// business wraps a deterministic proof failure as terminal.
func business(format string, args ...any) error {
	return &sdk.BusinessError{Err: errors.New(fmt.Sprintf(format, args...))}
}

// ProofRef is the Class B proof Job. The inline handler is the
// declared site contract admission checks; Proof is the identical
// bound handler.
var ProofRef = sdk.Job[ProofInput](App, "slack.connector.proof",
	sdk.Spec[ProofInput]{
		Permission: "slack.proof",
		LogicalKey: func(in ProofInput) string { return "slack-proof:" + in.RunID },
		Uses:       []sdk.CapabilityRef{BotRead, UserRead, BotPost, UserPost},
		Version:    1,
	},
	func(ctx sdk.Task, in ProofInput) error {
		if in.RunID == "" || in.ChannelID == "" {
			return business("run_id and channel_id are required")
		}
		botAuth, err := sdk.LoadAs(ctx, "bot.identity", func(r sdk.LoadReader) (ReadResp, error) {
			return readResp(r, BotRead, ReadReq{Op: OpAuthTest})
		})
		if err != nil {
			return err
		}
		if err := assertBotAuth(botAuth); err != nil {
			return err
		}
		userAuth, err := sdk.LoadAs(ctx, "user.identity", func(r sdk.LoadReader) (ReadResp, error) {
			return readResp(r, UserRead, ReadReq{Op: OpAuthTest})
		})
		if err != nil {
			return err
		}
		if err := assertUserAuth(userAuth); err != nil {
			return err
		}
		channels, err := sdk.LoadAs(ctx, "bot.channels", func(r sdk.LoadReader) (ReadResp, error) {
			return readResp(r, BotRead, ReadReq{Op: OpChannels, Limit: 200})
		})
		if err != nil {
			return err
		}
		if err := assertOK("bot.channels", channels); err != nil {
			return err
		}
		history, err := sdk.LoadAs(ctx, "user.history", func(r sdk.LoadReader) (ReadResp, error) {
			return readResp(r, UserRead, ReadReq{Op: OpHistory, Channel: in.ChannelID, Limit: 5})
		})
		if err != nil {
			return err
		}
		if err := assertOK("user.history", history); err != nil {
			return err
		}
		search, err := sdk.LoadAs(ctx, "user.search", func(r sdk.LoadReader) (ReadResp, error) {
			return readResp(r, UserRead, ReadReq{Op: OpSearch, Query: "hello", Limit: 1})
		})
		if err != nil {
			return err
		}
		if err := assertOK("user.search", search); err != nil {
			return err
		}
		denied, err := sdk.LoadAs(ctx, "bot.search.denied", func(r sdk.LoadReader) (ReadResp, error) {
			return readResp(r, BotRead, ReadReq{Op: OpSearch, Query: "hello", Limit: 1})
		})
		if err != nil {
			return err
		}
		if err := assertBotSearchDenied(denied); err != nil {
			return err
		}
		if !in.AllowPost {
			return nil
		}
		botRaw, err := sdk.Effect(ctx, "bot.post", BotPost, PostReq{Channel: in.ChannelID, Text: Marker(in.RunID, "bot")})
		if err != nil {
			return err
		}
		botPost, err := postResult("bot.post", botRaw)
		if err != nil {
			return err
		}
		botConfirm, err := sdk.LoadAs(ctx, "bot.confirm", func(r sdk.LoadReader) (ReadResp, error) {
			return readResp(r, BotRead, ReadReq{Op: OpHistory, Channel: in.ChannelID, Limit: 50})
		})
		if err != nil {
			return err
		}
		if err := confirmMessage("bot.confirm", botConfirm, botPost.TS, BotUserID, BotID); err != nil {
			return err
		}
		userRaw, err := sdk.Effect(ctx, "user.post", UserPost, PostReq{Channel: in.ChannelID, Text: Marker(in.RunID, "user")})
		if err != nil {
			return err
		}
		userPost, err := postResult("user.post", userRaw)
		if err != nil {
			return err
		}
		userConfirm, err := sdk.LoadAs(ctx, "user.confirm", func(r sdk.LoadReader) (ReadResp, error) {
			return readResp(r, UserRead, ReadReq{Op: OpHistory, Channel: in.ChannelID, Limit: 50})
		})
		if err != nil {
			return err
		}
		return confirmMessage("user.confirm", userConfirm, userPost.TS, UserID, "")
	},
)
