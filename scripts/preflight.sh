#!/usr/bin/env bash
# Preflight: protected-file custody and configuration, contents never read.
set -euo pipefail
SPRITE="${SPRITE:-hello}"
SECURE="${POC_SECURE_DIR:-/home/sprite/secure}"
sprite exec -s "$SPRITE" --no-stdin -- bash -lc '
set -euo pipefail
dir="'"$SECURE"'"
[ -d "$dir" ] || { echo "preflight: missing $dir (must be 0700)" >&2; exit 1; }
[ "$(stat -c %a "$dir")" = "700" ] || { echo "preflight: $dir must be 0700 (is $(stat -c %a "$dir"))" >&2; exit 1; }
for f in neon-dsn slack-signing-secret; do
  [ -f "$dir/$f" ] || { echo "preflight: missing $dir/$f" >&2; exit 1; }
  [ "$(stat -c %a "$dir/$f")" = "600" ] || { echo "preflight: $dir/$f must be 0600 (is $(stat -c %a "$dir/$f"))" >&2; exit 1; }
  [ -r "$dir/$f" ] || { echo "preflight: $dir/$f is not readable by the service identity" >&2; exit 1; }
done
echo "preflight: protected files present, 0700 directory / 0600 files, readable"
cd ~/slack-approvals
if [ ! -f service.env ]; then scripts/sprite-env.sh; fi
set -a; . ./service.env; set +a
go run ./cmd/slack-ingress -check
'
