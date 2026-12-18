#!/usr/bin/env bash
# Sprite-side: generate service.env (non-secret values + protected file paths)
# from live gateway discovery. Run inside the Sprite from the workspace root.
set -euo pipefail
cd "$(dirname "$0")/.."
secure="${POC_SECURE_DIR:-/home/sprite/secure}"
eval "$(scripts/gateway-env.sh)"
umask 077
cat > service.env <<EOF
POC_DB_DSN_FILE=$secure/neon-dsn
SLACK_SIGNING_SECRET_FILE=$secure/slack-signing-secret
POC_TEAM_ID=T0CMVDPLKPZ
POC_CHANNEL_ID=C0CU8MC77FA
SLACK_BOT_GATEWAY_URL=$SLACK_BOT_GATEWAY_URL
POC_PRINCIPALS='{"U0CNAKDLWRY":"owner"}'
POC_APPROVERS=owner
POC_ADDR=:8080
POC_MAX_CONNS=8
EOF
echo "sprite-env: service.env written (no secrets; paths and non-secret values only)"
