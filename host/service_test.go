package host

// Guardrail tests for the production service path: fail-closed configuration,
// redaction and non-destructive bootstrap.

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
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
	t.Setenv("SLACK_SIGNING_SECRET_FILE", "")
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

func TestServiceConfigMissingDSN(t *testing.T) {
	t.Setenv("POC_DB_DSN_FILE", "")
	t.Setenv("TEST_DATABASE_URL", "")
	t.Setenv("POC_DATABASE_URL", "")
	setValidServiceEnv(t)
	t.Setenv("POC_DB_DSN_FILE", "")
	if _, err := ServiceConfigFromEnv(); err == nil {
		t.Fatal("missing DSN accepted")
	}
}

func TestCapturedLogRedaction(t *testing.T) {
	setValidServiceEnv(t)
	cfg, err := ServiceConfigFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	var buf strings.Builder
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(prev)
	LogConfig(cfg)
	line := buf.String()
	if line == "" {
		t.Fatal("nothing logged")
	}
	for _, secret := range []string{"super-secret-signing", "user:pass"} {
		if strings.Contains(line, secret) {
			t.Fatalf("log leaks %q: %s", secret, line)
		}
	}
}

func TestShutdownOrdering(t *testing.T) {
	var order []string
	err := shutdown(context.Background(),
		fakeServer{onShutdown: func() { order = append(order, "http") }},
		func() error { order = append(order, "drain"); return nil },
		func() { order = append(order, "db") })
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(order, ">"); got != "http>drain>db" {
		t.Fatalf("order = %s, want http>drain>db", got)
	}
}

type fakeServer struct{ onShutdown func() }

func (f fakeServer) Shutdown(context.Context) error { f.onShutdown(); return nil }

// TestServiceHandlerSurface covers the production mux: health, readiness, the
// revision read, and readiness failing closed after shutdown.
func TestServiceHandlerSurface(t *testing.T) {
	dsn, err := DSNFromEnv()
	if err != nil {
		t.Skipf("no disposable PostgreSQL DSN: %v", err)
	}
	ctx := context.Background()
	sc := ServiceConfig{
		DSN: dsn, SigningSecret: "secret", TeamID: "T1", ChannelID: "C1",
		BotGatewayURL: "http://127.0.0.1:1", Principals: map[string]string{"U1": "owner"},
		Approvers: []string{"owner"}, Addr: ":0",
	}
	engine, err := NewService(ctx, sc)
	if err != nil {
		t.Fatal(err)
	}
	handler := engine.ServiceHandler(sc)
	for _, path := range []string{"/healthz", "/readyz"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s = %d", path, rec.Code)
		}
	}
	if _, err := engine.CurrentRevision(ctx, "no-such-approval"); err == nil {
		t.Fatal("unknown approval returned a revision")
	}
	if err := engine.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	engine.Close()
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("readyz after close = %d, want 503", rec.Code)
	}
}

func TestSigningSecretFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "signing")
	if err := os.WriteFile(file, []byte("file-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	setValidServiceEnv(t)
	t.Setenv("SLACK_SIGNING_SECRET", "")
	t.Setenv("SLACK_SIGNING_SECRET_FILE", file)
	cfg, err := ServiceConfigFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SigningSecret != "file-secret" {
		t.Fatalf("secret = %q", cfg.SigningSecret)
	}
	if strings.Contains(cfg.String(), "file-secret") {
		t.Fatal("String() leaks the file secret")
	}
	if err := os.Chmod(file, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ServiceConfigFromEnv(); err == nil || !strings.Contains(err.Error(), "0600") {
		t.Fatalf("mode 0644 accepted: %v", err)
	}
	if err := os.Chmod(file, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SLACK_SIGNING_SECRET_FILE", filepath.Join(dir, "missing"))
	if _, err := ServiceConfigFromEnv(); err == nil {
		t.Fatal("missing file accepted")
	}
	empty := filepath.Join(dir, "empty")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SLACK_SIGNING_SECRET_FILE", empty)
	if _, err := ServiceConfigFromEnv(); err == nil {
		t.Fatal("empty file accepted")
	}
}

func TestPostgres18VersionRule(t *testing.T) {
	cases := []struct {
		version string
		wantErr bool
	}{
		{"PostgreSQL 18.1 on x86_64-pc-linux-gnu", false},
		{"PostgreSQL 17.2 on x86_64-pc-linux-gnu", true},
		{"PostgreSQL 18", false},
		{"Neon PostgreSQL 18.0 (build abc)", false},
		{"", true},
	}
	for _, tc := range cases {
		if err := checkPostgres18(tc.version); (err != nil) != tc.wantErr {
			t.Errorf("checkPostgres18(%q) = %v, wantErr %v", tc.version, err, tc.wantErr)
		}
	}
}
