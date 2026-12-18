#!/usr/bin/env bash
# Read-only feasibility probe for the miniapps-app pivot. Ids only: no token,
# no secret, no configuration change. Runs inside the Sprite.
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
team_id="$(jq -r ".team_id // empty" <<<"$auth")"
bot="$(curl -sS "$B/bots.info?bot=$bot_id")"
app_id="$(jq -r ".bot.app_id // empty" <<<"$bot")"
bot_name="$(jq -r ".bot.name // empty" <<<"$bot")"
echo "== connector bot =="
echo "team=$team_id connector_app=$app_id name=\"$bot_name\" bot_id=$bot_id"
echo "== workspace bot users =="
curl -sS "$B/users.list?limit=200" | jq -c "[.members[]? | select(.is_bot) | {id, name}]"
echo "== #sprites members (C0CU8MC77FA) =="
curl -sS "$B/conversations.members?channel=C0CU8MC77FA&limit=200" | jq -c "{ok, error, members}"
echo "== outbound Slack methods referenced in source =="
grep -rhoE "\"(chat|conversations|auth|users|team|search|bots)\.[a-zA-Z.]+\"" \
  ~/slack-approvals/miniapp ~/slack-poc/miniapp --include="*.go" | sort -u
echo "== verdicts =="
echo "miniapps_app_id_ownership: UNKNOWN (Owner app UI)"
echo "miniapps_scopes: UNKNOWN (Owner app UI)"
echo "miniapps_bot_in_sprites: see members above (U0CP949MGC8 expected absent)"
echo "custom_connector_for_outbound: UNKNOWN (Fly dashboard, Owner action)"
echo "sprites_bot_signing_secret: PAUSED (not accessed)"
'
