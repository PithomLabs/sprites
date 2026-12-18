#!/usr/bin/env bash
# Verify or create the GitHub remote. Idempotent, never force, never rewrites.
set -euo pipefail
cd "$(dirname "$0")/.."
owner_repo="PithomLabs/sprites"
url="https://github.com/$owner_repo.git"

echo "== repository state before remote setup =="
echo "branch: $(git branch --show-current)"
echo "commits: $(git rev-list --count HEAD)"
echo "head: $(git rev-parse HEAD)"
echo "worktree: $(git status --porcelain | wc -l) changed path(s)"

if gh repo view "$owner_repo" >/dev/null 2>&1; then
  echo "remote repository exists: $owner_repo"
else
  echo "creating public repository $owner_repo"
  gh repo create "$owner_repo" --public --source=. --remote=origin --push=false
fi
if git remote get-url origin >/dev/null 2>&1; then
  current="$(git remote get-url origin)"
  [ "$current" = "$url" ] || { echo "origin is $current, expected $url - refusing to change it" >&2; exit 1; }
else
  git remote add origin "$url"
fi
git remote -v
