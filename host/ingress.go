package host

// Slack interaction ingress. The public URL is never authentication: every
// request is verified against the raw body with the Slack signing secret
// before anything is parsed. The synchronous path authenticates, maps the
// Slack user to a principal and durably delivers the decision; it performs no
// Flow work and acknowledges only after delivery commits.

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/PithomLabs/sprites/miniapp"
)

const (
	// MaxInteractionBytes bounds a Slack interaction body.
	MaxInteractionBytes = 256 << 10
	// SlackTimestampWindow is the accepted clock skew for a signed request.
	SlackTimestampWindow = 5 * time.Minute
)

// VerifySlackSignature checks the v0 signature over the exact raw body and
// rejects a stale or future timestamp. It is constant-time on the signature.
func VerifySlackSignature(secret string, now time.Time, timestamp, signature string, body []byte) error {
	if secret == "" {
		return errors.New("slack: signing secret required")
	}
	ts, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return errors.New("slack: malformed request timestamp")
	}
	skew := now.Sub(time.Unix(ts, 0))
	if skew > SlackTimestampWindow || skew < -SlackTimestampWindow {
		return errors.New("slack: stale request timestamp")
	}
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "v0:%s:%s", timestamp, body)
	want := "v0=" + hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(want), []byte(signature)) {
		return errors.New("slack: bad signature")
	}
	return nil
}

// SlackInteraction is the subset of a Block Kit interaction the ingress acts on.
type SlackInteraction struct {
	Type string `json:"type"`
	Team struct {
		ID string `json:"id"`
	} `json:"team"`
	Channel struct {
		ID string `json:"id"`
	} `json:"channel"`
	User struct {
		ID string `json:"id"`
	} `json:"user"`
	Actions []struct {
		ActionID string `json:"action_id"`
		Value    string `json:"value"`
		ActionTS string `json:"action_ts"`
	} `json:"actions"`
}

// IngressDeps is the application-owned ingress wiring.
type IngressDeps struct {
	// SigningSecret is delivered at the deployment boundary; never logged.
	SigningSecret string
	// TeamID is the one accepted Slack workspace.
	TeamID string
	// AllowedChannels restricts where cards may be acted on.
	AllowedChannels map[string]bool
	// Principals maps a verified Slack user id to a framework principal.
	Principals map[string]string
	// Revision reads the current subject revision (authoritative, not the payload).
	Revision func(ctx context.Context, approvalID string) (int64, error)
	// Decide durably delivers one decision (the approval.decide command).
	Decide func(ctx context.Context, principal string, in miniapp.DecideInput) (string, error)
	// Now is the clock (tests inject it).
	Now func() time.Time
}

// NewIngressHandler returns the Slack interaction endpoint.
func NewIngressHandler(d IngressDeps) http.Handler {
	if d.Now == nil {
		d.Now = time.Now
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if d.TeamID == "" {
			// Fail closed on unconfigured team identity.
			http.Error(w, "ingress misconfigured", http.StatusInternalServerError)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxInteractionBytes))
		if err != nil {
			http.Error(w, "body too large", http.StatusRequestEntityTooLarge)
			return
		}
		// Verify the ORIGINAL raw body before any parsing.
		if err := VerifySlackSignature(d.SigningSecret, d.Now(),
			r.Header.Get("X-Slack-Request-Timestamp"), r.Header.Get("X-Slack-Signature"), body); err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		form, err := url.ParseQuery(string(body))
		if err != nil {
			http.Error(w, "malformed body", http.StatusBadRequest)
			return
		}
		var in SlackInteraction
		if err := json.Unmarshal([]byte(form.Get("payload")), &in); err != nil {
			http.Error(w, "malformed payload", http.StatusBadRequest)
			return
		}
		if in.Team.ID != d.TeamID {
			http.Error(w, "unknown workspace", http.StatusForbidden)
			return
		}
		if !d.AllowedChannels[in.Channel.ID] {
			http.Error(w, "channel not allowed", http.StatusForbidden)
			return
		}
		if len(in.Actions) != 1 {
			http.Error(w, "one action required", http.StatusBadRequest)
			return
		}
		action := in.Actions[0]
		decision := decisionOfAction(action.ActionID)
		if decision == "" || action.Value == "" || action.ActionTS == "" {
			http.Error(w, "unsupported action", http.StatusBadRequest)
			return
		}
		principal, ok := d.Principals[in.User.ID]
		if !ok {
			// Acknowledge without acting: an unknown user is not an error Slack
			// should retry, and identity is not permission.
			w.WriteHeader(http.StatusOK)
			return
		}
		revision, err := d.Revision(r.Context(), action.Value)
		if err != nil {
			http.Error(w, "approval unavailable", http.StatusInternalServerError)
			return
		}
		// Interaction identity: user + approval + action_ts, never action_id.
		eventID := "slack:" + in.User.ID + ":" + action.Value + ":" + action.ActionTS
		if _, err := d.Decide(r.Context(), principal, miniapp.DecideInput{
			ApprovalID: action.Value, Decision: decision,
			ExpectedRevision: revision, EventID: eventID,
		}); err != nil {
			// Never acknowledge a failed durable delivery as success.
			http.Error(w, "decision not delivered", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
}

// decisionOfAction maps the card's action ids to the decision enum.
func decisionOfAction(actionID string) string {
	switch actionID {
	case "approve", "reject", "request_changes":
		return actionID
	default:
		return ""
	}
}
