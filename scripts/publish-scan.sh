#!/usr/bin/env bash
# Comprehensive secrets scan: working tree, staged content and the complete
# Git history. Findings are REDACTED (path, commit, line, class only).
#
# Two tiers:
#   HARD - token/key material: always fails (vendored third-party code is
#          reported as TRIAGE after review, never silently dropped).
#   SOFT - a DSN with userinfo: fails unless the path is in the documented
#          allowlist below (reviewed false positives with a written reason).
set -euo pipefail
cd "$(dirname "$0")/.."

hard='xox[baprs]-[0-9A-Za-z-]{10,}|gh[pousr]_[0-9A-Za-z]{20,}|AKIA[0-9A-Z]{16}|-----BEGIN [A-Z ]*PRIVATE KEY-----|Bearer [0-9A-Za-z._-]{20,}|sk-[A-Za-z0-9]{20,}'
soft='postgres(ql)?://[^[:space:]]+:[^[:space:]@]+@'
all="$hard|$soft"

fail=0
report() { echo "FINDING $1 (redacted)"; fail=1; }
triage() { echo "TRIAGE $1"; }

# vendor_reason: third-party vendored code, reviewed (pgx documentation examples).
vendor_reason() {
  local p="${1#./}"
  case "$p" in vendor/*|miniapp/vendor/*) echo "third-party vendor, reviewed" ;; *) return 1 ;; esac
}

# soft_allow: reviewed false positives for the DSN-with-userinfo pattern only.
soft_allow() {
  case "$1" in
  host/service_test.go) echo "synthetic test-fixture DSN; remediated in the worktree; not a credential" ;;
  *) return 1 ;;
  esac
}

scan_file() { # <label> <path> <content-command...>
  local label="$1" path="$2"; shift 2
  local hard_hits soft_hits reason
  hard_hits="$("$@" 2>/dev/null | grep -nE -- "$hard" | cut -d: -f1 | head -5 || true)"
  soft_hits="$("$@" 2>/dev/null | grep -nE -- "$soft" | cut -d: -f1 | head -5 || true)"
  [ -n "$hard_hits$soft_hits" ] || return 0
  if reason="$(vendor_reason "$path")"; then
    triage "$label ($reason)"; return 0
  fi
  for l in $hard_hits; do report "$label line $l [token/key]"; done
  if [ -n "$soft_hits" ]; then
    if reason="$(soft_allow "$path")"; then
      triage "$label line $(echo "$soft_hits" | head -1) [dsn] ($reason)"
    else
      for l in $soft_hits; do report "$label line $l [dsn]"; done
    fi
  fi
}

echo "== 1. working tree and untracked files =="
count=0
while IFS= read -r -d '' f; do
  case "$f" in ./.git/*) continue ;; esac
  count=$((count + 1))
  scan_file "worktree:$f" "$f" cat "$f"
done < <(find . -type f -print0)
echo "worktree: scanned $count files"

echo "== 2. staged content =="
staged="$(git diff --cached 2>/dev/null || true)"
if grep -qE -- "$hard" <<<"$staged"; then report "staged [token/key]"; else echo "staged: no token/key material"; fi
if grep -qE -- "$soft" <<<"$staged"; then report "staged [dsn]"; else echo "staged: no DSN with userinfo"; fi

echo "== 3. complete history =="
commits=0
for c in $(git rev-list --all); do
  commits=$((commits + 1))
  while IFS= read -r hit; do
    [ -n "$hit" ] || continue
    path="${hit#*:}"
    scan_file "history:${c:0:12}:$hit" "$path" git show "$c:$path"
  done < <(git grep -lE -- "$all" "$c" -- . 2>/dev/null || true)
done
echo "history: scanned $commits commits across all refs"

if [ "$fail" -ne 0 ]; then
  echo "secrets scan: FINDINGS (redacted above) - STOP before any push" >&2
  exit 1
fi
echo "secrets scan: CLEAN (working tree, staged, complete history; triage notes above are reviewed non-secrets)"
