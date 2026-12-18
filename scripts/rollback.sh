#!/usr/bin/env bash
# Rollback: stop the ingress service and restore URL authentication.
set -euo pipefail
SPRITE="${SPRITE:-hello}"
sprite exec -s "$SPRITE" --no-stdin -- bash -lc 'sprite-env services stop slack-ingress || true; sprite-env services get slack-ingress || true'
sprite url update --auth sprite -s "$SPRITE" || true
echo "rollback: service stopped and URL auth restored"
