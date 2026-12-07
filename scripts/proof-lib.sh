#!/usr/bin/env bash
# Shared plumbing for the proof-*.sh real-host scripts. Source it after setting
# PROOF_NAME; a script's own cleanup() runs on every exit, including failures.
# shellcheck disable=SC2034

: "${PROOF_NAME:?set PROOF_NAME before sourcing proof-lib.sh}"
: "${LEVELRAIL_API_URL:?set LEVELRAIL_API_URL to the host under test}"
: "${LEVELRAIL_TOKEN:?set LEVELRAIL_TOKEN}"
for tool in curl jq; do command -v "$tool" >/dev/null || { echo "$PROOF_NAME: $tool is required" >&2; exit 2; }; done

API="${LEVELRAIL_API_URL%/}"
CLI="${PROOF_CLI:-levelrail-cli}"
WAIT="${PROOF_WAIT_SECONDS:-240}"
SSH_TARGET="${PROOF_SSH:-}"
RUN="$(date +%H%M%S)-$((RANDOM % 9000 + 1000))"
WORK="$(mktemp -d)"
chmod 700 "$WORK"
# The token travels in a private header file, never on a command line.
(umask 077; printf 'Authorization: Bearer %s\n' "$LEVELRAIL_TOKEN" >"$WORK/auth")
FAIL=0
CODE=""
CREATED_APPS=()

log() { printf '%s\n' "$PROOF_NAME: $*"; }
pass() { log "PASS $*"; }
fail() { log "FAIL $*"; FAIL=1; }
die() { fail "$*"; exit 1; }

# api METHOD PATH [BODY|@FILE]: sets CODE, leaves the response in $WORK/body.
api() {
  local method="$1" path="$2" data="${3:-}" auth="${API_AUTH:-$WORK/auth}"
  local args=(-sS -m "${API_TIMEOUT:-60}" -X "$method" -H "@$auth" -o "$WORK/body" -w '%{http_code}')
  if [ -n "$data" ]; then
    case "$data" in @*) ;; *) printf '%s' "$data" >"$WORK/req"; data="@$WORK/req" ;; esac
    args+=(-H "Content-Type: ${API_CONTENT_TYPE:-application/json}" --data-binary "$data")
  fi
  : >"$WORK/body"
  CODE="$(curl "${args[@]}" "$API$path")" || CODE=000
}
body() { cat "$WORK/body"; }
brief() { head -c 300 "$WORK/body" | tr '\n' ' '; }
# want LABEL CODE...: dies unless the last api call answered with one of the codes.
want() {
  local label="$1" c
  shift
  for c in "$@"; do [ "$CODE" = "$c" ] && return 0; done
  die "$label: HTTP $CODE $(brief)"
}

need_cli() { command -v "$CLI" >/dev/null || die "levelrail CLI not found, set PROOF_CLI"; }
# The explicit address and token override any saved CLI profile.
cli() { APP_API_URL="$API" APP_API_TOKEN="$LEVELRAIL_TOKEN" "$CLI" "$@"; }

need_ssh() { [ -n "$SSH_TARGET" ] || die "set PROOF_SSH (ssh target of the host under test): $*"; }
host_ssh() { ssh -o BatchMode=yes -o ConnectTimeout=15 "$SSH_TARGET" "$@"; }

# wait_for SECONDS COMMAND...: retries every 3s until the command succeeds.
wait_for() {
  local until=$((SECONDS + $1))
  shift
  while true; do
    "$@" && return 0
    [ "$SECONDS" -ge "$until" ] && return 1
    sleep 3
  done
}

# create_app NAME JSON: refuses an existing name, so cleanup only ever removes our own.
create_app() {
  api GET "/api/v1/apps/$1"
  [ "$CODE" = 404 ] || die "refusing to use app $1: it is not free (HTTP $CODE)"
  api POST /api/v1/apps "$2"
  want "create app $1" 200 201
  CREATED_APPS+=("$1")
}

# delete_app NAME: also removes the retained NAME-dep... copies a deploy can leave.
delete_app() {
  local sib
  api GET /api/v1/apps
  if [ "$CODE" = 200 ]; then
    for sib in $(jq -r --arg p "$1-dep" '.[] | select(.name | startswith($p)) | .name' "$WORK/body"); do
      api DELETE "/api/v1/apps/$sib"
    done
  fi
  api DELETE "/api/v1/apps/$1"
  case "$CODE" in 2* | 404) ;; *) log "WARNING: delete app $1 answered HTTP $CODE, remove it by hand" ;; esac
}
delete_created_apps() {
  local a
  for a in ${CREATED_APPS[@]+"${CREATED_APPS[@]}"}; do delete_app "$a"; done
}

auto_host() { api GET "/api/v1/apps/$1/auto-host" && [ "$CODE" = 200 ] && jq -r '.hostname // empty' "$WORK/body"; }

proof_exit() {
  local rc=$?
  set +e
  [ "$rc" -ne 0 ] && FAIL=1
  log "cleanup"
  declare -F cleanup >/dev/null && cleanup
  rm -rf "$WORK"
  if [ "$FAIL" = 0 ]; then log "RESULT PASS"; else log "RESULT FAIL"; fi
  exit "$FAIL"
}
trap proof_exit EXIT
trap 'exit 130' INT TERM
