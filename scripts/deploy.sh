#!/usr/bin/env bash
# Deployment operations for the dedicated ingress Sprite.
#   deploy.sh credentials <sprite>
#   deploy.sh sync <sprite>
#   deploy.sh service <sprite>
#   deploy.sh verify <sprite>
#   deploy.sh restart-recovery <sprite>
#   deploy.sh rollback <sprite>
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
action="${1:?usage: deploy.sh <action> <sprite>}"
SPRITE="${2:?usage: deploy.sh <action> <sprite>}"
SECURE_HOST="${POC_SECURE_HOST_DIR:-/home/chaschel/sprite/secure}"
REMOTE="${REMOTE_DIR:-/home/sprite/slack-approvals}"

case "$action" in
credentials)
  [ -r "$SECURE_HOST/neon-dsn" ] && [ -r "$SECURE_HOST/slack-signing-secret" ] || {
    echo "deploy: credentials: place neon-dsn and slack-signing-secret in $SECURE_HOST (0700/0600)" >&2
    exit 1
  }
  sprite exec -s "$SPRITE" --no-stdin -- bash -lc 'mkdir -p /home/sprite/secure && chmod 700 /home/sprite/secure' >/dev/null 2>&1 || true
  sprite file push -s "$SPRITE" -p "$SECURE_HOST/neon-dsn" "$SECURE_HOST/slack-signing-secret" /home/sprite/secure/ >/dev/null
  sprite exec -s "$SPRITE" --no-stdin -- bash -lc '
set -e
chmod 600 /home/sprite/secure/neon-dsn /home/sprite/secure/slack-signing-secret
chown sprite:sprite /home/sprite/secure /home/sprite/secure/neon-dsn /home/sprite/secure/slack-signing-secret 2>/dev/null || true
echo "protected file permissions (contents not read):"
stat -c "%a %U %n" /home/sprite/secure /home/sprite/secure/neon-dsn /home/sprite/secure/slack-signing-secret
test -r /home/sprite/secure/neon-dsn && test -r /home/sprite/secure/slack-signing-secret && echo "readable by the service identity"'
  ;;
sync)
  sprite exec -s "$SPRITE" --no-stdin -- bash -lc "mkdir -p $REMOTE/scripts /home/sprite/bin" >/dev/null
  tar -C "$ROOT/bin" -cf - slack-ingress approval-create approval-inspect |
    sprite exec -s "$SPRITE" --stdin -- bash -lc "mkdir -p /home/sprite/bin && tar -C /home/sprite/bin -xf - && chmod +x /home/sprite/bin/*"
  sprite file push -s "$SPRITE" -p "$ROOT/scripts/serve.sh" "$ROOT/scripts/gateway-env.sh" "$ROOT/scripts/sprite-env.sh" "$REMOTE/scripts/" >/dev/null
  sprite exec -s "$SPRITE" --no-stdin -- bash -lc "set -e; chmod +x $REMOTE/scripts/*.sh /home/sprite/bin/slack-ingress /home/sprite/bin/approval-create /home/sprite/bin/approval-inspect; cd $REMOTE && scripts/sprite-env.sh"
  ;;
service)
  sprite exec -s "$SPRITE" --no-stdin -- bash -lc "if sprite-env services get slack-ingress >/dev/null 2>&1; then sprite-env services restart slack-ingress; else sprite-env services create slack-ingress --cmd $REMOTE/scripts/serve.sh --http-port 8080 --duration 5s; fi; sprite-env services get slack-ingress"
  ;;
verify)
  sprite exec -s "$SPRITE" --no-stdin -- bash -lc '
for i in $(seq 1 30); do
  if curl -fsS -o /dev/null http://127.0.0.1:8080/healthz && curl -fsS -o /dev/null http://127.0.0.1:8080/readyz; then
    echo "verify: healthz and readyz OK"; exit 0
  fi
  sleep 2
done
echo "verify: service did not become healthy" >&2
sprite-env services get slack-ingress || true
exit 1'
  ;;
restart-recovery)
  sprite exec -s "$SPRITE" --no-stdin -- bash -lc '
sprite-env services restart slack-ingress
for i in $(seq 1 30); do
  if curl -fsS -o /dev/null http://127.0.0.1:8080/healthz && curl -fsS -o /dev/null http://127.0.0.1:8080/readyz; then
    echo "restart-recovery: OK after restart"; exit 0
  fi
  sleep 2
done
echo "restart-recovery: not healthy after restart" >&2
exit 1'
  ;;
rollback)
  sprite exec -s "$SPRITE" --no-stdin -- bash -lc 'sprite-env services stop slack-ingress || true' || true
  sprite url update --auth sprite -s "$SPRITE" || true
  echo "rollback: service stopped and URL auth restored"
  ;;
*)
  echo "usage: deploy.sh <credentials|sync|service|verify|restart-recovery|rollback> <sprite>" >&2
  exit 2
  ;;
esac
