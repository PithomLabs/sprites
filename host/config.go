package host

// Production ingress configuration. Read from the environment, validated
// fail-closed, never rendered with secrets.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// ServiceConfig is the validated production configuration.
type ServiceConfig struct {
	DSN           string
	SigningSecret string
	TeamID        string
	ChannelID     string
	BotGatewayURL string
	Principals    map[string]string
	Approvers     []string
	Addr          string
	MaxConns      int
}

// ServiceConfigFromEnv reads and validates:
//
//	POC_DB_DSN_FILE         file holding the PostgreSQL DSN
//	SLACK_SIGNING_SECRET_FILE  protected file (0600) with the signing secret
//	SLACK_SIGNING_SECRET    test-only inline fallback
//	POC_TEAM_ID             the one accepted Slack workspace
//	POC_CHANNEL_ID          the one allowed channel
//	SLACK_BOT_GATEWAY_URL   connector gateway base from gateway discovery
//	POC_PRINCIPALS          JSON object: Slack user id -> principal
//	POC_APPROVERS           comma-separated principals allowed to decide
//	POC_ADDR                listen address (default :8080)
//	POC_MAX_CONNS           bounded pool size (default 8)
func ServiceConfigFromEnv() (ServiceConfig, error) {
	dsn, err := DSNFromEnv()
	if err != nil {
		return ServiceConfig{}, err
	}
	secret, err := signingSecretFromEnv()
	if err != nil {
		return ServiceConfig{}, err
	}
	cfg := ServiceConfig{
		DSN:           dsn,
		SigningSecret: secret,
		TeamID:        os.Getenv("POC_TEAM_ID"),
		ChannelID:     os.Getenv("POC_CHANNEL_ID"),
		BotGatewayURL: strings.TrimSuffix(os.Getenv("SLACK_BOT_GATEWAY_URL"), "/"),
		Addr:          os.Getenv("POC_ADDR"),
		MaxConns:      8,
	}
	if cfg.Addr == "" {
		cfg.Addr = ":8080"
	}
	if raw := os.Getenv("POC_MAX_CONNS"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 100 {
			return ServiceConfig{}, fmt.Errorf("host: POC_MAX_CONNS must be 1..100")
		}
		cfg.MaxConns = n
	}
	if raw := os.Getenv("POC_PRINCIPALS"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &cfg.Principals); err != nil {
			return ServiceConfig{}, fmt.Errorf("host: POC_PRINCIPALS must be a JSON object of Slack user id to principal: %w", err)
		}
	}
	for _, a := range strings.Split(os.Getenv("POC_APPROVERS"), ",") {
		if a = strings.TrimSpace(a); a != "" {
			cfg.Approvers = append(cfg.Approvers, a)
		}
	}
	for _, required := range []struct{ name, value string }{
		{"SLACK_SIGNING_SECRET_FILE or SLACK_SIGNING_SECRET", cfg.SigningSecret},
		{"POC_TEAM_ID", cfg.TeamID},
		{"POC_CHANNEL_ID", cfg.ChannelID},
		{"SLACK_BOT_GATEWAY_URL", cfg.BotGatewayURL},
	} {
		if required.value == "" {
			return ServiceConfig{}, fmt.Errorf("host: %s is required", required.name)
		}
	}
	if len(cfg.Principals) == 0 {
		return ServiceConfig{}, fmt.Errorf("host: POC_PRINCIPALS must map at least one Slack user")
	}
	if len(cfg.Approvers) == 0 {
		return ServiceConfig{}, fmt.Errorf("host: POC_APPROVERS must list at least one approver")
	}
	return cfg, nil
}

// signingSecretFromEnv enforces file custody when SLACK_SIGNING_SECRET_FILE is
// set: the file must be 0600 and non-empty. Contents are never rendered.
func signingSecretFromEnv() (string, error) {
	file := os.Getenv("SLACK_SIGNING_SECRET_FILE")
	if file == "" {
		return os.Getenv("SLACK_SIGNING_SECRET"), nil
	}
	info, err := os.Stat(file)
	if err != nil {
		return "", fmt.Errorf("host: signing secret file: %w", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		return "", fmt.Errorf("host: signing secret file must be 0600 (is %04o)", perm)
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return "", fmt.Errorf("host: signing secret file: %w", err)
	}
	secret := strings.TrimSpace(string(raw))
	if secret == "" {
		return "", errors.New("host: signing secret file is empty")
	}
	return secret, nil
}

// String renders the configuration without secrets.
func (c ServiceConfig) String() string {
	return fmt.Sprintf("ServiceConfig{addr:%s team:%s channel:%s principals:%d approvers:%d max_conns:%d gateway:%s dsn:<redacted> signing_secret:<redacted>}",
		c.Addr, c.TeamID, c.ChannelID, len(c.Principals), len(c.Approvers), c.MaxConns, c.BotGatewayURL)
}
