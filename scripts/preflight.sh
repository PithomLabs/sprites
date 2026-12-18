#!/usr/bin/env bash
# Preflight in the target Sprite: protected-file custody and configuration,
# contents never read. Usage: preflight.sh <sprite>
set -euo pipefail
SPRITE="${1:?usage: preflight.sh <sprite>}"
sprite exec -s "$SPRITE" --no-stdin -- bash -lc '
set -euo pipefail
dir=/home/sprite/secure
[ -d "$dir" ] || { echo "preflight: missing $dir (must be 0700)" >&2; exit 1; }
[ "$(stat -c %a "$dir")" = "700" ] || { echo "preflight: $dir must be 0700 (is $(stat -c %a "$dir"))" >&2; exit 1; }
for f in neon-dsn slack-signing-secret; do
  [ -f "$dir/$f" ] || { echo "preflight: missing $dir/$f" >&2; exit 1; }
  [ "$(stat -c %a "$dir/$f")" = "600" ] || { echo "preflight: $dir/$f must be 0600 (is $(stat -c %a "$dir/$f"))" >&2; exit 1; }
  [ -r "$dir/$f" ] || { echo "preflight: $dir/$f is not readable by the service identity" >&2; exit 1; }
done
echo "preflight: protected files present, 0700 directory / 0600 files, readable"
cd /home/sprite/slack-approvals
set -a; . ./service.env; set +a
/home/sprite/bin/slack-ingress -check
'
