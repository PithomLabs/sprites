#!/usr/bin/env bash
# Discover the Slack connector gateway endpoints from inside the Sprite.
# Prints shell assignments only; it never prints or stores a credential.
#
#   eval "$(scripts/gateway-env.sh)"
set -euo pipefail
LIST_URL="${SPRITES_GATEWAY_LIST:-https://api.sprites.dev/v1/gateway/list}"
raw="$(curl -fsS "$LIST_URL")"
bot="$(jq -r '.connections[]? | select(.provider=="slack_bot") | .gateway_base_url' <<<"$raw" | head -1)"
user="$(jq -r '.connections[]? | select(.provider=="slack") | .gateway_base_url' <<<"$raw" | head -1)"
bot_id="$(jq -r '.connections[]? | select(.provider=="slack_bot") | .id' <<<"$raw" | head -1)"
user_id="$(jq -r '.connections[]? | select(.provider=="slack") | .id' <<<"$raw" | head -1)"
if [ -z "$bot" ] || [ -z "$user" ]; then
  echo "gateway-env: Slack Bot and/or Slack User connection is not available to this Sprite" >&2
  jq -r '.available[]? | select(.provider=="slack_bot" or .provider=="slack") | "setup: \(.display_name): \(.setup_url)"' <<<"$raw" >&2 || true
  exit 1
fi
printf 'export SLACK_BOT_GATEWAY_URL=%q\n' "$bot"
printf 'export SLACK_USER_GATEWAY_URL=%q\n' "$user"
printf 'export SLACK_BOT_CONNECTION_ID=%q\n' "$bot_id"
printf 'export SLACK_USER_CONNECTION_ID=%q\n' "$user_id"
