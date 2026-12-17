package miniapp

// Slack capability adapters: typed API v3 capabilities whose only
// outbound surface is the framework-owned sdk.Connection transport.
// No credential, header or HTTP client is ever held here.

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	sdk "github.com/PithomLabs/miniapp-studio/sdk"
)

// ReadOp is the closed set of Slack read operations this POC allows.
// A raw path is never accepted from a caller.
type ReadOp string

const (
	OpAuthTest ReadOp = "auth.test"
	OpChannels ReadOp = "conversations.list"
	OpHistory  ReadOp = "conversations.history"
	OpSearch   ReadOp = "search.messages"
)

// ReadReq is one typed read request.
type ReadReq struct {
	Op      ReadOp
	Channel string
	Oldest  string
	Query   string
	Limit   int
	// Types narrows conversations.list. Empty means public_channel;
	// private_channel is used only to prove the missing_scope denial.
	Types string
}

// ReadResp is one bounded provider reply. Slack-level errors are data
// (OK false, Error set) so a proof can assert expected denials; only
// transport failures are Go errors.
type ReadResp struct {
	Status int
	OK     bool
	Error  string
	Body   json.RawMessage
}

// PostReq is one message post.
type PostReq struct {
	Channel string
	Text    string
	// Blocks carries an optional Block Kit payload.
	Blocks json.RawMessage
}

// PostResp is one message post result.
type PostResp struct {
	Status  int
	OK      bool
	Error   string
	TS      string
	Channel string
	User    string
	BotID   string
	Body    json.RawMessage
}

// SlackError is a definitive Slack-level rejection of a mutating call.
type SlackError struct {
	Status int
	Code   string
}

func (e *SlackError) Error() string {
	return fmt.Sprintf("slack: %s (status %d)", e.Code, e.Status)
}

// ReadCap adapts one identity's read-only Slack surface.
type ReadCap struct{ id string }

// Ref names the declared capability.
func (c ReadCap) Ref() sdk.CapabilityRef { return sdk.CapabilityRef{ID: c.id} }

// Read issues exactly one constrained provider read.
func (c ReadCap) Read(ctx any, conn sdk.Connection, req ReadReq) (ReadResp, error) {
	pr, err := providerRead(req)
	if err != nil {
		return ReadResp{}, err
	}
	resp, err := conn.Do(ctx, pr)
	if err != nil {
		return ReadResp{}, fmt.Errorf("slack read %s: %w", c.id, err)
	}
	out := ReadResp{Status: resp.StatusCode, Body: json.RawMessage(resp.Body)}
	var slack struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if len(resp.Body) > 0 {
		_ = json.Unmarshal(resp.Body, &slack)
	}
	out.OK, out.Error = slack.OK, slack.Error
	return out, nil
}

// providerRead maps the closed op enum to the exact Slack request.
func providerRead(req ReadReq) (sdk.ProviderRequest, error) {
	q := map[string]string{}
	switch req.Op {
	case OpAuthTest:
	case OpChannels:
		types := req.Types
		if types == "" {
			types = "public_channel"
		}
		q["types"] = types
	case OpHistory:
		if req.Channel == "" {
			return sdk.ProviderRequest{}, errors.New("slack: history requires a channel")
		}
		q["channel"] = req.Channel
		if req.Oldest != "" {
			q["oldest"] = req.Oldest
		}
		if req.Limit > 0 {
			q["limit"] = strconv.Itoa(req.Limit)
		}
	case OpSearch:
		if req.Query == "" {
			return sdk.ProviderRequest{}, errors.New("slack: search requires a query")
		}
		q["query"] = req.Query
		if req.Limit > 0 {
			q["count"] = strconv.Itoa(req.Limit)
		}
	default:
		return sdk.ProviderRequest{}, fmt.Errorf("slack: unknown read op %q", req.Op)
	}
	return sdk.ProviderRequest{Method: "GET", Path: string(req.Op), Query: q}, nil
}

// PostCap adapts one identity's message-posting Slack surface as a
// durable Effect: Call sends, Reconcile resolves ambiguity from
// channel history, Classify maps failures to the outcome protocol.
type PostCap struct{ id string }

// Ref names the declared capability.
func (c PostCap) Ref() sdk.CapabilityRef { return sdk.CapabilityRef{ID: c.id} }

// Call issues one attempt of the mutating provider call.
func (c PostCap) Call(ctx any, conn sdk.Connection, req PostReq, _ sdk.EffectID) (PostResp, error) {
	if req.Channel == "" || req.Text == "" {
		return PostResp{}, errors.New("slack: post requires channel and text")
	}
	body, err := json.Marshal(postBody(req))
	if err != nil {
		return PostResp{}, err
	}
	resp, err := conn.Do(ctx, sdk.ProviderRequest{
		Method: "POST",
		Path:   "chat.postMessage",
		Header: map[string]string{"Content-Type": "application/json"},
		Body:   body,
	})
	if err != nil {
		return PostResp{}, fmt.Errorf("slack post %s: %w", c.id, err)
	}
	out := decodePost(resp.StatusCode, resp.Body)
	if !out.OK {
		return out, &SlackError{Status: out.Status, Code: out.Error}
	}
	return out, nil
}

// Reconcile resolves an ambiguous post from channel history: the
// unique text marker is authoritative. A truncated history page is
// Unknown, never NotApplied, so a retry cannot double-send.
func (c PostCap) Reconcile(ctx any, conn sdk.Connection, req PostReq, _ sdk.EffectID) (PostResp, sdk.Outcome, error) {
	if req.Channel == "" || req.Text == "" {
		return PostResp{}, sdk.OutcomeUnknown, errors.New("slack: reconcile requires channel and text")
	}
	resp, err := conn.Do(ctx, sdk.ProviderRequest{
		Method: "GET",
		Path:   "conversations.history",
		Query:  map[string]string{"channel": req.Channel, "limit": "200"},
	})
	if err != nil {
		return PostResp{}, sdk.OutcomeUnknown, nil
	}
	var page struct {
		OK       bool `json:"ok"`
		HasMore  bool `json:"has_more"`
		Messages []struct {
			TS    string `json:"ts"`
			Text  string `json:"text"`
			User  string `json:"user"`
			BotID string `json:"bot_id"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(resp.Body, &page); err != nil || !page.OK {
		return PostResp{}, sdk.OutcomeUnknown, nil
	}
	for _, m := range page.Messages {
		if m.Text == req.Text {
			return PostResp{Status: resp.StatusCode, OK: true, TS: m.TS, Channel: req.Channel,
				User: m.User, BotID: m.BotID}, sdk.OutcomeApplied, nil
		}
	}
	if page.HasMore {
		return PostResp{}, sdk.OutcomeUnknown, nil
	}
	return PostResp{}, sdk.OutcomeNotApplied, nil
}

// Classify maps a Call error to the effect outcome protocol. Only a
// definitive Slack rejection (4xx, including 429) proves the message
// was not applied; transport failures and Slack 5xx stay Unknown.
func (c PostCap) Classify(err error) sdk.Outcome {
	var se *SlackError
	if errors.As(err, &se) && se.Status >= 400 && se.Status < 500 {
		return sdk.OutcomeNotApplied
	}
	return sdk.OutcomeUnknown
}

// postBody is the exact chat.postMessage JSON: text always, blocks when
// present.
func postBody(req PostReq) map[string]any {
	body := map[string]any{"channel": req.Channel, "text": req.Text}
	if len(req.Blocks) > 0 {
		body["blocks"] = req.Blocks
	}
	return body
}

func decodePost(status int, body []byte) PostResp {	out := PostResp{Status: status, Body: json.RawMessage(body)}
	var slack struct {
		OK      bool   `json:"ok"`
		Error   string `json:"error"`
		TS      string `json:"ts"`
		Channel string `json:"channel"`
		Message struct {
			User  string `json:"user"`
			BotID string `json:"bot_id"`
		} `json:"message"`
	}
	if len(body) > 0 {
		_ = json.Unmarshal(body, &slack)
	}
	out.OK, out.Error, out.TS, out.Channel = slack.OK, slack.Error, slack.TS, slack.Channel
	out.User, out.BotID = slack.Message.User, slack.Message.BotID
	return out
}

// AuthInfo is the identity asserted by auth.test.
type AuthInfo struct {
	UserID string `json:"user_id"`
	BotID  string `json:"bot_id"`
	TeamID string `json:"team_id"`
	User   string `json:"user"`
	Team   string `json:"team"`
}

// Auth decodes an auth.test reply.
func (r ReadResp) Auth() (AuthInfo, error) {
	var a AuthInfo
	if !r.OK {
		return a, fmt.Errorf("slack: auth.test failed: %s", r.Error)
	}
	if err := json.Unmarshal(r.Body, &a); err != nil {
		return a, err
	}
	return a, nil
}

// Message is one channel history record.
type Message struct {
	TS    string `json:"ts"`
	User  string `json:"user"`
	BotID string `json:"bot_id"`
	Text  string `json:"text"`
}

// History is one channel history page.
type History struct {
	Messages []Message
	HasMore  bool
}

// Messages decodes a conversations.history reply.
func (r ReadResp) Messages() (History, error) {
	var h History
	if !r.OK {
		return h, fmt.Errorf("slack: conversations.history failed: %s", r.Error)
	}
	var page struct {
		HasMore  bool      `json:"has_more"`
		Messages []Message `json:"messages"`
	}
	if err := json.Unmarshal(r.Body, &page); err != nil {
		return h, err
	}
	h.Messages, h.HasMore = page.Messages, page.HasMore
	return h, nil
}

// Channel is one Slack conversation record.
type Channel struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	IsMember bool   `json:"is_member"`
}

// Channels decodes a conversations.list reply.
func (r ReadResp) Channels() ([]Channel, error) {
	if !r.OK {
		return nil, fmt.Errorf("slack: conversations.list failed: %s", r.Error)
	}
	var page struct {
		Channels []Channel `json:"channels"`
	}
	if err := json.Unmarshal(r.Body, &page); err != nil {
		return nil, err
	}
	return page.Channels, nil
}

// SearchTotal decodes search.messages' total count.
func (r ReadResp) SearchTotal() (int, error) {
	if !r.OK {
		return 0, fmt.Errorf("slack: search.messages failed: %s", r.Error)
	}
	var page struct {
		Messages struct {
			Total int `json:"total"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(r.Body, &page); err != nil {
		return 0, err
	}
	return page.Messages.Total, nil
}
