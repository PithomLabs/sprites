#!/usr/bin/env bash
# Verify the remote matches local: same HEAD commit and same tree digest.
set -euo pipefail
cd "$(dirname "$0")/.."
branch="$(git branch --show-current)"
local_head="$(git rev-parse HEAD)"
local_tree="$(git rev-parse HEAD^{tree})"
remote_head="$(git ls-remote origin "refs/heads/$branch" | cut -f1)"
echo "local  head=$local_head tree=$local_tree"
echo "remote head=$remote_head"
[ -n "$remote_head" ] || { echo "remote branch missing" >&2; exit 1; }
[ "$local_head" = "$remote_head" ] || { echo "HEAD mismatch" >&2; exit 1; }
git fetch -q origin
remote_tree="$(git rev-parse "origin/$branch^{tree}")"
echo "remote tree=$remote_tree"
[ "$local_tree" = "$remote_tree" ] || { echo "tree mismatch" >&2; exit 1; }
echo "publish:verify: remote matches local"
