package host

// Offline ingress tests: the signature table and the acknowledgement contract.

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/PithomLabs/sprites/miniapp"
)

const testSecret = "test-signing-secret"

func sign(secret string, at time.Time, body string) (timestamp, signature string) {
	timestamp = fmt.Sprint(at.Unix())
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "v0:%s:%s", timestamp, body)
	return timestamp, "v0=" + hex.EncodeToString(mac.Sum(nil))
}

func TestSlackSignatureTable(t *testing.T) {
	now := time.Unix(1700000000, 0)
	body := "payload=%7B%7D"
	goodTS, goodSig := sign(testSecret, now, body)
	cases := []struct {
		name      string
		secret    string
		timestamp string
		signature string
		body      string
		wantErr   bool
	}{
		{"valid", testSecret, goodTS, goodSig, body, false},
		{"wrong secret", "other", goodTS, goodSig, body, true},
		{"tampered body", testSecret, goodTS, goodSig, body + "x", true},
		{"stale timestamp", testSecret, fmt.Sprint(now.Add(-10 * time.Minute).Unix()), goodSig, body, true},
		{"future timestamp", testSecret, fmt.Sprint(now.Add(10 * time.Minute).Unix()), goodSig, body, true},
		{"malformed timestamp", testSecret, "not-a-number", goodSig, body, true},
		{"empty signature", testSecret, goodTS, "", body, true},
		{"empty secret", "", goodTS, goodSig, body, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := VerifySlackSignature(tc.secret, now, tc.timestamp, tc.signature, []byte(tc.body))
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}

type ingressFixture struct {
	now     time.Time
	decided []miniapp.DecideInput
	h       http.Handler
}

func newIngressFixture(t *testing.T, decideErr error) *ingressFixture {
	t.Helper()
	f := &ingressFixture{now: time.Unix(1700000000, 0)}
	f.h = NewIngressHandler(IngressDeps{
		SigningSecret:   testSecret,
		TeamID:          "T1",
		AllowedChannels: map[string]bool{"C1": true},
		Principals:      map[string]string{"U1": "approver"},
		Revision:        func(context.Context, string) (int64, error) { return 3, nil },
		Decide: func(_ context.Context, principal string, in miniapp.DecideInput) (string, error) {
			if decideErr != nil {
				return "", decideErr
			}
			f.decided = append(f.decided, in)
			return "delivered", nil
		},
		Now: func() time.Time { return f.now },
	})
	return f
}

func (f *ingressFixture) request(t *testing.T, mutate func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	return f.requestPayload(t, `{"type":"block_actions","team":{"id":"T1"},"channel":{"id":"C1"},"user":{"id":"U1"},"actions":[{"action_id":"approve","value":"apr-1","action_ts":"1700000000.0001"}]}`, mutate)
}

func (f *ingressFixture) requestPayload(t *testing.T, payload string, mutate func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	body := url.Values{"payload": {payload}}.Encode()
	ts, sig := sign(testSecret, f.now, body)
	req := httptest.NewRequest(http.MethodPost, "/slack/interactions", strings.NewReader(body))
	req.Header.Set("X-Slack-Request-Timestamp", ts)
	req.Header.Set("X-Slack-Signature", sig)
	if mutate != nil {
		mutate(req)
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	return rec
}

func TestIngressAckLatency(t *testing.T) {
	f := newIngressFixture(t, nil)
	start := time.Now()
	rec := f.request(t, nil)
	elapsed := time.Since(start)
	if elapsed > 3*time.Second {
		t.Fatalf("acknowledgement took %s, budget is 3s", elapsed)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if len(f.decided) != 1 {
		t.Fatalf("decided = %d, want 1", len(f.decided))
	}
	got := f.decided[0]
	if got.ApprovalID != "apr-1" || got.Decision != "approve" || got.ExpectedRevision != 3 ||
		got.EventID != "slack:U1:apr-1:1700000000.0001" {
		t.Fatalf("delivered = %+v", got)
	}
}

func TestIngressRefusals(t *testing.T) {
	t.Run("bad signature is unauthorized and delivers nothing", func(t *testing.T) {
		f := newIngressFixture(t, nil)
		rec := f.request(t, func(r *http.Request) { r.Header.Set("X-Slack-Signature", "v0=deadbeef") })
		if rec.Code != http.StatusUnauthorized || len(f.decided) != 0 {
			t.Fatalf("status = %d decided = %d", rec.Code, len(f.decided))
		}
	})
	t.Run("unknown user is acknowledged without acting", func(t *testing.T) {
		f := newIngressFixture(t, nil)
		rec := f.requestPayload(t, `{"type":"block_actions","team":{"id":"T1"},"channel":{"id":"C1"},"user":{"id":"U-stranger"},"actions":[{"action_id":"approve","value":"apr-1","action_ts":"1700000000.0001"}]}`, nil)
		if rec.Code != http.StatusOK || len(f.decided) != 0 {
			t.Fatalf("status = %d decided = %d", rec.Code, len(f.decided))
		}
	})
	t.Run("a failed delivery is never acknowledged as success", func(t *testing.T) {
		f := newIngressFixture(t, errors.New("delivery failed"))
		rec := f.request(t, nil)
		if rec.Code == http.StatusOK {
			t.Fatalf("status = %d, want a failure status", rec.Code)
		}
	})
	t.Run("wrong team is forbidden", func(t *testing.T) {
		f := newIngressFixture(t, nil)
		rec := f.requestPayload(t, `{"type":"block_actions","team":{"id":"T2"},"channel":{"id":"C1"},"user":{"id":"U1"},"actions":[{"action_id":"approve","value":"apr-1","action_ts":"1.1"}]}`, nil)
		if rec.Code != http.StatusForbidden || len(f.decided) != 0 {
			t.Fatalf("status = %d decided = %d", rec.Code, len(f.decided))
		}
	})
	t.Run("disallowed channel is forbidden", func(t *testing.T) {
		f := newIngressFixture(t, nil)
		rec := f.requestPayload(t, `{"type":"block_actions","team":{"id":"T1"},"channel":{"id":"C-other"},"user":{"id":"U1"},"actions":[{"action_id":"approve","value":"apr-1","action_ts":"1.1"}]}`, nil)
		if rec.Code != http.StatusForbidden || len(f.decided) != 0 {
			t.Fatalf("status = %d decided = %d", rec.Code, len(f.decided))
		}
	})
	t.Run("malformed payload is a bad request", func(t *testing.T) {
		f := newIngressFixture(t, nil)
		rec := f.requestPayload(t, `not-json`, nil)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d", rec.Code)
		}
	})
	t.Run("unsupported action is a bad request", func(t *testing.T) {
		f := newIngressFixture(t, nil)
		rec := f.requestPayload(t, `{"type":"block_actions","team":{"id":"T1"},"channel":{"id":"C1"},"user":{"id":"U1"},"actions":[{"action_id":"delete_everything","value":"apr-1","action_ts":"1.1"}]}`, nil)
		if rec.Code != http.StatusBadRequest || len(f.decided) != 0 {
			t.Fatalf("status = %d decided = %d", rec.Code, len(f.decided))
		}
	})
	t.Run("non-POST is method not allowed", func(t *testing.T) {
		f := newIngressFixture(t, nil)
		req := httptest.NewRequest(http.MethodGet, "/slack/interactions", nil)
		rec := httptest.NewRecorder()
		f.h.ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("status = %d", rec.Code)
		}
	})
	t.Run("oversized body is rejected", func(t *testing.T) {
		f := newIngressFixture(t, nil)
		big := "payload=" + strings.Repeat("a", MaxInteractionBytes+1024)
		req := httptest.NewRequest(http.MethodPost, "/slack/interactions", strings.NewReader(big))
		rec := httptest.NewRecorder()
		f.h.ServeHTTP(rec, req)
		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("status = %d", rec.Code)
		}
	})
	t.Run("empty team configuration fails closed", func(t *testing.T) {
		h := NewIngressHandler(IngressDeps{SigningSecret: testSecret})
		req := httptest.NewRequest(http.MethodPost, "/slack/interactions", strings.NewReader("payload=%7B%7D"))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d", rec.Code)
		}
	})
}
