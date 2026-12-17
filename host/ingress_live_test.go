//go:build live

package host

// Live ingress gate: sends one signed Slack interaction to a deployed ingress
// service after the Owner has authorized the public URL and the click. It is
// NOT RUN until POC_INGRESS_URL, SLACK_SIGNING_SECRET and POC_APPROVAL_ID are
// provided and the Owner authorizes the live step.

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func TestLiveOwnerClick(t *testing.T) {
	if os.Getenv("POC_LIVE_CLICK") != "1" {
		t.Skip("POC_LIVE_CLICK != 1: live click not authorized")
	}
	ingressURL := os.Getenv("POC_INGRESS_URL")
	secret := os.Getenv("SLACK_SIGNING_SECRET")
	approvalID := os.Getenv("POC_APPROVAL_ID")
	userID := os.Getenv("POC_SLACK_USER_ID")
	channelID := os.Getenv("POC_CHANNEL_ID")
	if ingressURL == "" || secret == "" || approvalID == "" || userID == "" || channelID == "" {
		t.Fatal("POC_INGRESS_URL, SLACK_SIGNING_SECRET, POC_APPROVAL_ID, POC_SLACK_USER_ID and POC_CHANNEL_ID are required")
	}
	payload := fmt.Sprintf(`{"type":"block_actions","team":{"id":%q},"channel":{"id":%q},"user":{"id":%q},"actions":[{"action_id":"approve","value":%q,"action_ts":%q}]}`,
		os.Getenv("POC_SLACK_TEAM_ID"), channelID, userID, approvalID, fmt.Sprint(time.Now().Unix()))
	body := url.Values{"payload": {payload}}.Encode()
	ts, sig := sign(secret, time.Now(), body)
	req, err := http.NewRequest(http.MethodPost, strings.TrimSuffix(ingressURL, "/")+"/slack/interactions", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Slack-Request-Timestamp", ts)
	req.Header.Set("X-Slack-Signature", sig)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ingress status = %d", resp.StatusCode)
	}
}
