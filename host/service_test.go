package host

// Guardrail tests for the production service path: fail-closed configuration,
// redaction and non-destructive bootstrap.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func setValidServiceEnv(t *testing.T) {
	t.Helper()
	dsnFile := filepath.Join(t.TempDir(), "dsn")
	if err := os.WriteFile(dsnFile, []byte("postgres://user:pass@127.0.0.1:5432/db"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("POC_DB_DSN_FILE", dsnFile)
	t.Setenv("SLACK_SIGNING_SECRET", "super-secret-signing")
	t.Setenv("POC_TEAM_ID", "T1")
	t.Setenv("POC_CHANNEL_ID", "C1")
	t.Setenv("SLACK_BOT_GATEWAY_URL", "https://api.sprites.dev/v1/gateway/slack_bot/x")
	t.Setenv("POC_PRINCIPALS", `{"U1":"owner"}`)
	t.Setenv("POC_APPROVERS", "owner")
}

func TestServiceConfigFailsClosed(t *testing.T) {
	for _, key := range []string{
		"SLACK_SIGNING_SECRET", "POC_TEAM_ID", "POC_CHANNEL_ID",
		"SLACK_BOT_GATEWAY_URL", "POC_PRINCIPALS", "POC_APPROVERS",
	} {
		t.Run("missing "+key, func(t *testing.T) {
			setValidServiceEnv(t)
			t.Setenv(key, "")
			if _, err := ServiceConfigFromEnv(); err == nil {
				t.Fatalf("%s empty accepted", key)
			}
		})
	}
	t.Run("malformed principals", func(t *testing.T) {
		setValidServiceEnv(t)
		t.Setenv("POC_PRINCIPALS", "not-json")
		if _, err := ServiceConfigFromEnv(); err == nil {
			t.Fatal("malformed principals accepted")
		}
	})
	t.Run("valid", func(t *testing.T) {
		setValidServiceEnv(t)
		cfg, err := ServiceConfigFromEnv()
		if err != nil {
			t.Fatal(err)
		}
		if len(cfg.Principals) != 1 || len(cfg.Approvers) != 1 || cfg.Addr != ":8080" {
			t.Fatalf("cfg = %+v", cfg)
		}
	})
}

func TestServiceConfigRedacts(t *testing.T) {
	setValidServiceEnv(t)
	cfg, err := ServiceConfigFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	rendered := cfg.String()
	for _, secret := range []string{"super-secret-signing", "user:pass"} {
		if strings.Contains(rendered, secret) {
			t.Fatalf("String() leaks %q: %s", secret, rendered)
		}
	}
	if !strings.Contains(rendered, "<redacted>") {
		t.Fatalf("String() = %s, want redaction markers", rendered)
	}
}

// TestNewServiceKeepsExistingData proves the production bootstrap is
// non-destructive: a row written before NewService survives it.
func TestNewServiceKeepsExistingData(t *testing.T) {
	dsn, err := DSNFromEnv()
	if err != nil {
		t.Skipf("no disposable PostgreSQL DSN: %v", err)
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := createPOCTables(ctx, pool); err != nil {
		t.Fatal(err)
	}
	const marker = "apr-production-survives"
	if _, err := pool.Exec(ctx, `DELETE FROM approval_requests WHERE approval_id = $1`, marker); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO approval_requests
(approval_id, exec_ref, signal, subject_id, subject_revision, subject_digest, channel_id, state)
VALUES ($1, 'v1:seed', 'approval.decision', 'subj', 1, $2, 'C1', 'pending')`, marker, strings.Repeat("e", 64)); err != nil {
		t.Fatal(err)
	}
	engine, err := NewService(ctx, ServiceConfig{
		DSN: dsn, SigningSecret: "s", TeamID: "T1", ChannelID: "C1",
		BotGatewayURL: "http://127.0.0.1:1", Principals: map[string]string{"U1": "owner"},
		Approvers: []string{"owner"}, Addr: ":0",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM approval_requests WHERE approval_id = $1`, marker).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("production bootstrap destroyed data: rows = %d", n)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM approval_requests WHERE approval_id = $1`, marker); err != nil {
		t.Fatal(err)
	}
}
