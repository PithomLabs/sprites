package host

// Production ingress configuration. Read from the environment, validated
// fail-closed, never rendered with secrets.

import (
	"encoding/json"
	"fmt"
	"os"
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
}

// ServiceConfigFromEnv reads and validates:
//
//	POC_DB_DSN_FILE       file holding the PostgreSQL DSN
//	SLACK_SIGNING_SECRET  delivered at the deployment boundary
//	POC_TEAM_ID           the one accepted Slack workspace
//	POC_CHANNEL_ID        the one allowed channel
//	SLACK_BOT_GATEWAY_URL connector gateway base from gateway discovery
//	POC_PRINCIPALS        JSON object: Slack user id -> principal
//	POC_APPROVERS         comma-separated principals allowed to decide
//	POC_ADDR              listen address (default :8080)
func ServiceConfigFromEnv() (ServiceConfig, error) {
	dsn, err := DSNFromEnv()
	if err != nil {
		return ServiceConfig{}, err
	}
	cfg := ServiceConfig{
		DSN:           dsn,
		SigningSecret: os.Getenv("SLACK_SIGNING_SECRET"),
		TeamID:        os.Getenv("POC_TEAM_ID"),
		ChannelID:     os.Getenv("POC_CHANNEL_ID"),
		BotGatewayURL: strings.TrimSuffix(os.Getenv("SLACK_BOT_GATEWAY_URL"), "/"),
		Addr:          os.Getenv("POC_ADDR"),
	}
	if cfg.Addr == "" {
		cfg.Addr = ":8080"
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
		{"SLACK_SIGNING_SECRET", cfg.SigningSecret},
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

// String renders the configuration without secrets.
func (c ServiceConfig) String() string {
	return fmt.Sprintf("ServiceConfig{addr:%s team:%s channel:%s principals:%d approvers:%d gateway:%s dsn:<redacted> signing_secret:<redacted>}",
		c.Addr, c.TeamID, c.ChannelID, len(c.Principals), len(c.Approvers), c.BotGatewayURL)
}
