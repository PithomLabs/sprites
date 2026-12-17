#!/usr/bin/env bash
# Fail if Slack credential material or a caller credential header appears.
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"
fail=0
if grep -RInE --exclude-dir=.git --exclude-dir=vendor 'xox[bpasoe]-[0-9A-Za-z-]{10,}' . ; then
  echo "secret-scan: Slack token material found" >&2
  fail=1
fi
if grep -RInE --include='*.go' --exclude-dir=vendor 'Header: map\[string\]string\{"Authorization"' . ; then
  echo "secret-scan: caller Authorization header found" >&2
  fail=1
fi
if [ "$fail" -eq 0 ]; then
  echo "secret-scan: OK (no Slack token material, no caller Authorization header)"
fi
exit "$fail"
