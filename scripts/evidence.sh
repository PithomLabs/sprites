#!/usr/bin/env bash
# Generate the live evidence artifact: values only, no credentials.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
SPRITE="${1:-${SPRITE:-}}"
[ -n "$SPRITE" ] || { echo "usage: $0 <sprite>" >&2; exit 2; }
OUT="$ROOT/docs/live-evidence.txt"
{
  echo "Slack Approvals - live POC evidence"
  echo "generated_at: $(date -u +%Y-%m-%dT%H:%M:%SZ)"
  echo "commit: $(git -C "$ROOT" rev-parse HEAD)"
  echo "design: v7 5de727e748f9f5f1d464e83bfcbc1be1a969652335e5b19566ca72d92d7ac90b"
  echo "plans: live aa3d4ca3c59794889df52c62eef46dcf262926b772ec503b6d13ff05f1e142a4 taskfile 15c141a4df2da16abdd9d2dc2fa44082a432dfee2a1e2b7bf6c094553e9496dc"
  echo "service: sprite $SPRITE, url $(sprite info -s "$SPRITE" 2>/dev/null | sed -n 's/^URL: //p')"
  echo "--- approval state ---"
  sprite exec -s "$SPRITE" --no-stdin -- bash -lc '
    cd ~/slack-approvals; set -a; . ./service.env; set +a
    if [ -x ~/bin/approval-inspect ]; then ~/bin/approval-inspect; else go run ./cmd/approval-inspect; fi 2>&1 || true' || true
} > "$OUT"
echo "evidence: wrote $OUT"
sha256sum "$OUT"
