#!/usr/bin/env bash
# Verify the Owner's decision click: the approval applied and the revision
# moved, with a bounded wait. Reads state only; prints no credentials.
set -euo pipefail
SPRITE="${1:-${SPRITE:-}}"
[ -n "$SPRITE" ] || { echo "usage: $0 <sprite>" >&2; exit 2; }
APPROVAL_ID="${APPROVAL_ID:-}"
sprite exec -s "$SPRITE" --no-stdin -- bash -lc '
set -euo pipefail
cd ~/slack-approvals
set -a; . ./service.env; set +a
run_inspect() { if [ -x ~/bin/approval-inspect ]; then ~/bin/approval-inspect "$@"; else go run ./cmd/approval-inspect "$@"; fi; }
run_inspect -approval-id "'"$APPROVAL_ID"'" -wait 120s'
