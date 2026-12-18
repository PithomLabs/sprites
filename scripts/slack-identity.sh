#!/usr/bin/env bash
# Verify the Slack app identity behind the Bot connector. Ids only: no token,
# no secret, no app change. Runs the probe inside the Sprite.
set -euo pipefail
SPRITE="${1:-${SPRITE:-}}"
[ -n "$SPRITE" ] || { echo "usage: $0 <sprite>" >&2; exit 2; }
sprite exec -s "$SPRITE" --no-stdin -- bash -lc '
set -euo pipefail
cd ~/slack-approvals
eval "$(scripts/gateway-env.sh)"
B="$SLACK_BOT_GATEWAY_URL"
auth="$(curl -sS "$B/auth.test")"
bot_id="$(jq -r ".bot_id // empty" <<<"$auth")"
user_id="$(jq -r ".user_id // empty" <<<"$auth")"
team_id="$(jq -r ".team_id // empty" <<<"$auth")"
[ -n "$bot_id" ] || { echo "slack-identity: auth.test failed: $auth" >&2; exit 1; }
bot="$(curl -sS "$B/bots.info?bot=$bot_id")"
app_id="$(jq -r ".bot.app_id // empty" <<<"$bot")"
bot_name="$(jq -r ".bot.name // empty" <<<"$bot")"
[ -n "$app_id" ] || { echo "slack-identity: bots.info gave no app_id: $bot" >&2; exit 1; }
team_domain="$(curl -sS "$B/team.info" | jq -r ".team.domain // empty")"
bot_users="$(curl -sS "$B/users.list?limit=200" | jq -c "[.members[]? | select(.is_bot) | {id, name}]")"
echo "slack-identity: team=$team_id ($team_domain) bot_user=$user_id bot_id=$bot_id app_id=$app_id bot_name=\"$bot_name\""
echo "slack-identity: bot users: $bot_users"
miniapps="A0CNJDY6H8U"
if [ "$app_id" = "$miniapps" ]; then
  echo "slack-identity: MATCH - connector app is miniapps ($miniapps)"
else
  echo "slack-identity: MISMATCH - connector app $app_id (Sprites Bot) != miniapps $miniapps"
fi
'
