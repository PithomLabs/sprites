#!/usr/bin/env bash
# Push the current branch without force. Credentials come from the authenticated
# gh session; nothing is printed.
set -euo pipefail
cd "$(dirname "$0")/.."
branch="$(git branch --show-current)"
[ -n "$branch" ] || { echo "no current branch" >&2; exit 1; }
echo "pushing $branch to origin (no force)"
git push -u origin "$branch"
