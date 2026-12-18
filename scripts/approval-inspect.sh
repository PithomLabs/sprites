#!/usr/bin/env bash
# Report one approval's durable state without waiting.
# Usage: approval-inspect.sh <sprite> [approval-id]
set -euo pipefail
SPRITE="${1:-${SPRITE:-}}"
[ -n "$SPRITE" ] || { echo "usage: $0 <sprite> [approval-id]" >&2; exit 2; }
APPROVAL_ID="${2:-${APPROVAL_ID:-}}"
sprite exec -s "$SPRITE" --no-stdin -- bash -lc '
set -euo pipefail
cd ~/slack-approvals
set -a; . ./service.env; set +a
run_inspect() { if [ -x ~/bin/approval-inspect ]; then ~/bin/approval-inspect "$@"; else go run ./cmd/approval-inspect "$@"; fi; }
run_inspect -approval-id "'"$APPROVAL_ID"'"'
