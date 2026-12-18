#!/usr/bin/env bash
# Deployment operations: sync | build | service | verify.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
SPRITE="${SPRITE:-hello}"
REMOTE="${REMOTE_DIR:-/home/sprite/slack-approvals}"
action="${1:?usage: deploy.sh sync|build|service|verify}"

case "$action" in
sync)
  tar --exclude=.git --exclude=vendor -C "$ROOT" -cf - . |
    sprite exec -s "$SPRITE" --stdin -- bash -lc "mkdir -p $REMOTE && tar -C $REMOTE -xf -"
  sprite exec -s "$SPRITE" --no-stdin -- bash -lc "cd $REMOTE && scripts/sprite-env.sh"
  ;;
build)
  sprite exec -s "$SPRITE" --no-stdin -- bash -lc "
    set -euo pipefail
    mkdir -p ~/bin
    cd $REMOTE
    GOFLAGS=-mod=mod go build -o ~/bin/slack-ingress ./cmd/slack-ingress
    ls -l ~/bin/slack-ingress"
  ;;
service)
  sprite exec -s "$SPRITE" --no-stdin -- bash -lc '
    set -euo pipefail
    if sprite-env services get slack-ingress >/dev/null 2>&1; then
      sprite-env services restart slack-ingress
    else
      sprite-env services create slack-ingress --cmd /home/sprite/slack-approvals/scripts/serve.sh --http-port 8080 --duration 5s
    fi
    sprite-env services get slack-ingress'
  ;;
verify)
  sprite exec -s "$SPRITE" --no-stdin -- bash -lc '
    set -euo pipefail
    for i in $(seq 1 30); do
      if curl -fsS -o /dev/null http://127.0.0.1:8080/healthz && curl -fsS -o /dev/null http://127.0.0.1:8080/readyz; then
        echo "deploy:verify: healthz and readyz OK"; exit 0
      fi
      sleep 2
    done
    echo "deploy:verify: service did not become healthy" >&2
    sprite-env services get slack-ingress || true
    exit 1'
  ;;
*)
  echo "usage: deploy.sh sync|build|service|verify" >&2; exit 2 ;;
esac
