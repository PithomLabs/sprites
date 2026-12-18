#!/usr/bin/env bash
# Sprite-side service entry: load the protected configuration and exec the
# ingress binary. Never prints a credential.
set -euo pipefail
cd "$(dirname "$0")/.."
set -a
# shellcheck disable=SC1091
. ./service.env
set +a
exec /home/sprite/bin/slack-ingress
