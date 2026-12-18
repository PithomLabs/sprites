#!/usr/bin/env bash
# Discover the Slack connector gateway endpoints from inside the Sprite.
# Selection order for the bot gateway: an explicit SLACK_BOT_GATEWAY_URL, the
# slack-miniapps custom connector, then the legacy slack_bot provider.
# Prints shell assignments only; it never prints or stores a credential.
#
#   eval "$(scripts/gateway-env.sh)"
set -euo pipefail
LIST_URL="${SPRITES_GATEWAY_LIST:-https://api.sprites.dev/v1/gateway/list}"
raw="$(curl -fsS "$LIST_URL")"

select_conn() { # <jq filter over .connections[]>
  jq -r "$1" <<<"$raw" | head -1
}

bot="${SLACK_BOT_GATEWAY_URL:-}"
bot_id=""
if [ -z "$bot" ]; then
  bot="$(select_conn '.connections[]? | select(.provider=="custom_api" and .display_name=="slack-miniapps") | .gateway_base_url')"
  bot_id="$(select_conn '.connections[]? | select(.provider=="custom_api" and .display_name=="slack-miniapps") | .id')"
fi
if [ -z "$bot" ]; then
  bot="$(select_conn '.connections[]? | select(.provider=="slack_bot") | .gateway_base_url')"
  bot_id="$(select_conn '.connections[]? | select(.provider=="slack_bot") | .id')"
fi
user="$(select_conn '.connections[]? | select(.provider=="slack") | .gateway_base_url')"
user_id="$(select_conn '.connections[]? | select(.provider=="slack") | .id')"

if [ -z "$bot" ]; then
  echo "gateway-env: no Slack Bot gateway (slack-miniapps custom_api or slack_bot) is available to this Sprite" >&2
  exit 1
fi
printf 'export SLACK_BOT_GATEWAY_URL=%q\n' "$bot"
if [ -n "$bot_id" ]; then
  printf 'export SLACK_BOT_CONNECTION_ID=%q\n' "$bot_id"
fi
if [ -n "$user" ]; then
  printf 'export SLACK_USER_GATEWAY_URL=%q\n' "$user"
fi
if [ -n "$user_id" ]; then
  printf 'export SLACK_USER_CONNECTION_ID=%q\n' "$user_id"
fi
