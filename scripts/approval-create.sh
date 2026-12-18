#!/usr/bin/env bash
# Create one synthetic approval through the O1(a) harness, inside the Sprite.
set -euo pipefail
SPRITE="${1:-${SPRITE:-}}"
[ -n "$SPRITE" ] || { echo "usage: $0 <sprite>" >&2; exit 2; }
sprite exec -s "$SPRITE" --no-stdin -- bash -lc '
set -euo pipefail
cd ~/slack-approvals
set -a; . ./service.env; set +a
stamp="$(date -u +%Y%m%dT%H%M%SZ)"
digest="$(printf "%s" "poc-live-$stamp" | sha256sum | cut -d" " -f1)"
run_create() { if [ -x ~/bin/approval-create ]; then ~/bin/approval-create "$@"; else go run ./cmd/approval-create "$@"; fi; }
run_create -confirm \
  -approval-id "apr-live-$stamp" \
  -subject "poc-live-$stamp" \
  -revision 1 \
  -digest "$digest" \
  -risk low \
  -approver owner'
