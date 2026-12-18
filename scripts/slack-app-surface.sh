#!/usr/bin/env bash
# Slack app surface check: what the API can prove about Socket Mode and Event
# Subscriptions, and what only the app UI can. Prints ids only, never a token.
# Usage: slack-app-surface.sh <sprite>
set -euo pipefail
SPRITE="${1:-${SPRITE:-}}"
[ -n "$SPRITE" ] || { echo "usage: $0 <sprite>" >&2; exit 2; }
SPRITE_URL="${SPRITE_URL:-https://slack-ingress-lco.sprites.app}"

sprite exec -s "$SPRITE" --no-stdin -- bash -lc '
set -euo pipefail
cd /home/sprite/slack-approvals
eval "$(scripts/gateway-env.sh)"
B="$SLACK_BOT_GATEWAY_URL"
echo "== identity =="
auth="$(curl -sS "$B/auth.test")"
bot_id="$(jq -r ".bot_id // empty" <<<"$auth")"
jq -c "{ok, error, user_id, bot_id, team_id, user}" <<<"$auth"
curl -sS "$B/bots.info?bot=$bot_id" | jq -c "{ok, error, app_id: .bot.app_id, name: .bot.name}"
echo "== can the bot token open a Socket Mode connection? =="
curl -sS -X POST "$B/apps.connections.open" | jq -c "{ok, error}"
'

echo "== does the ingress endpoint accept Slack event traffic? =="
code="$(curl -sS -o /tmp/opencode/url-verification.out -w "%{http_code}" \
  -X POST -H "Content-Type: application/json" \
  -d '{"type":"url_verification","challenge":"probe"}' \
  "$SPRITE_URL/slack/interactions" || true)"
echo "url_verification probe: http=$code body=$(head -c 120 /tmp/opencode/url-verification.out 2>/dev/null || true)"

echo "== verdicts =="
echo "socket_mode_in_use: UNKNOWN from the API - app UI only; the bot token cannot open a socket (see above), an app-level token would be required"
echo "event_subscriptions_enabled: UNKNOWN - app UI only; if enabled, do NOT point its Request URL at /slack/interactions (the service does not support events)"
