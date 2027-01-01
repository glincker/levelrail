#!/usr/bin/env bash
#
# verify-instant-undo.sh: live check on a dev box that instant undo parks the
# previous release and a rollback starts that same container, with no rebuild.
#
# Requires: Go, Docker, curl, jq. Uses a scratch data dir and ports
# 18099 (API), 18081/18444 (ingress); removes everything on exit.
set -uo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SCRATCH="$(mktemp -d "${TMPDIR:-/tmp}/levelrail-undo.XXXXXX")"
BIN="$SCRATCH/levelrail"
API="http://127.0.0.1:18099"
TOKEN="dev-root-token"
APP="undo-verify-$$"
V1="nginx:alpine"
V2="nginx:stable-alpine"
# Attempts (1s apiece) to wait for each container state.
WAIT="${VERIFY_WAIT_SECONDS:-120}"
PID=""
PASS=0

log() { echo "[verify-undo] $*"; }
fail() {
  log "FAIL: $*"
  docker ps -a --filter "name=${APP}" --format '[verify-undo] container {{.Names}} {{.Image}} {{.Status}}'
  grep -E 'parked|rollback|application/' "$SCRATCH/server.log" 2>/dev/null | tail -12 | cut -c1-240
  exit 1
}
ok() { PASS=$((PASS + 1)); log "ok: $*"; }

cleanup() {
  [ -n "$PID" ] && kill "$PID" 2>/dev/null && wait "$PID" 2>/dev/null
  for c in $(docker ps -aq --filter "name=${APP}"); do docker rm -f "$c" >/dev/null 2>&1; done
  rm -rf "$SCRATCH"
}
trap cleanup EXIT

api() { # method path [json]
  curl -s -o "$SCRATCH/body" -w '%{http_code}' -X "$1" -H "Authorization: Bearer $TOKEN" \
    -H 'Content-Type: application/json' ${3:+-d "$3"} "$API$2"
}
wait_for() { # description cmd...
  local d="$1" i=0; shift
  until "$@"; do i=$((i + 1)); [ "$i" -ge "$WAIT" ] && fail "timed out: $d"; sleep 1; done
}
container() { # image status
  docker ps -a --no-trunc --filter "name=${APP}" --filter "status=$2" --format '{{.ID}} {{.Image}}' |
    awk -v img="$1" '$2 == img { print $1; exit }'
}
has() { [ -n "$(container "$1" "$2")" ]; }
undo_ready() { [ "$(api GET "/api/v1/apps/$APP")" = "200" ] && [ "$(jq -r '.instant_undo.ready' "$SCRATCH/body")" = "true" ]; }

docker info >/dev/null 2>&1 || fail "docker daemon not reachable"
for img in "$V1" "$V2"; do docker pull -q "$img" >/dev/null || fail "cannot pull $img"; done

log "building control plane"
(cd "$REPO_ROOT" && go build -o "$BIN" ./cmd/levelrail) || fail "build failed"

log "starting control plane with instant undo on and a short hold"
(cd "$REPO_ROOT" && exec env APP_DEV_MODE=1 APP_ADMIN_USERNAME=dev APP_ADMIN_PASSWORD=dev \
  APP_DATA_DIR="$SCRATCH/data" APP_HTTP_ADDR=":18099" APP_AGENT_ADDR=":19544" \
  APP_INGRESS_HTTP_ADDR=":18081" APP_INGRESS_HTTPS_ADDR=":18444" APP_AUTO_PLACEMENT=false \
  APP_INSTANT_UNDO_ENABLED=on APP_DEPLOY_DRAIN_TIMEOUT=2s APP_DEPLOY_PREVIOUS_RELEASE_HOLD=5s \
  APP_DEPLOY_WATCH_MODE=off "$BIN" >"$SCRATCH/server.log" 2>&1) &
PID=$!
wait_for "control plane healthy" curl -sf -o /dev/null "$API/api/v1/brand"
[ "$(api PUT /api/v1/settings/runtime/deploy.instant_undo '{"value":true}')" = "200" ] \
  || fail "turn instant undo on: $(cat "$SCRATCH/body")"

log "deploying $APP with $V1"
[ "$(api POST /api/v1/apps "{\"name\":\"$APP\",\"image\":\"$V1\",\"port\":80}")" = "201" ] \
  || fail "create app: $(cat "$SCRATCH/body")"
first_deploy="$(jq -r '.deploy_attempt_id // empty' "$SCRATCH/body")"
[ -n "$first_deploy" ] || fail "no deploy attempt recorded for the first release"
wait_for "v1 running" has "$V1" running
first_id="$(container "$V1" running)"
ok "v1 running"

log "deploying $V2"
[ "$(api POST "/api/v1/apps/$APP/deploys" "{\"image\":\"$V2\"}")" = "202" ] \
  || fail "deploy v2: $(cat "$SCRATCH/body")"
wait_for "v2 running" has "$V2" running
wait_for "v1 parked (stopped, not removed)" has "$V1" exited
[ "$(container "$V1" exited)" = "$first_id" ] || fail "the parked container is not the original v1"
ok "previous release is parked"
wait_for "app status reports instant undo ready" undo_ready
ok "status says instant undo ready"

log "rolling back"
started=$(date +%s)
code="$(api POST "/api/v1/apps/$APP/deploys/$first_deploy/rollback" '{"confirm":true}')"
[ "$code" = "202" ] || fail "rollback returned $code: $(cat "$SCRATCH/body")"
wait_for "v1 running again" has "$V1" running
took=$(($(date +%s) - started))
[ "$(container "$V1" running)" = "$first_id" ] || fail "v1 was recreated, not started from the parked container"
ok "rollback started the parked container in ${took}s, no rebuild and no recreate"

log "ALL $PASS CHECKS PASSED"
