#!/usr/bin/env bash
# Real-host proof: export an image app, a web plus postgres compose app and a
# git built app as plain Docker Compose, then run the exports without Levelrail.
# The throwaway apps and the compose projects it starts are removed on exit.
#
# Required env:
#   LEVELRAIL_API_URL   HTTPS dashboard address of the host under test
#   LEVELRAIL_TOKEN     API token with root access (short lived)
#   PROOF_BUILD_REPO    public git repository with a Dockerfile, for the git built case
# One of:
#   PROOF_SSH           ssh target of a Docker host that runs the exports
#   PROOF_RUN_LOCAL=1   run the exports with the local Docker instead
# Optional env:
#   PROOF_BUILD_REF     branch of PROOF_BUILD_REPO (default main)
#   PROOF_CLI           CLI binary (default levelrail-cli)
#   PROOF_BASE_IMAGE    image with sh and httpd (default busybox:1.36)
#   PROOF_PORT_BASE     first loopback port the exports bind (default 28710)
#   PROOF_WAIT_SECONDS  wait for each stage (default 240)
set -euo pipefail

PROOF_NAME=proof-export
. "$(dirname "$0")/proof-lib.sh"
need_cli
: "${PROOF_BUILD_REPO:?set PROOF_BUILD_REPO}"
if [ -z "$SSH_TARGET" ] && [ "${PROOF_RUN_LOCAL:-}" != 1 ]; then die "set PROOF_SSH or PROOF_RUN_LOCAL=1 to say where the exports run"; fi
BASE_IMAGE="${PROOF_BASE_IMAGE:-busybox:1.36}"
PORT_IMAGE="${PROOF_PORT_BASE:-28710}"
PORT_STACK=$((PORT_IMAGE + 1))
MARKER="proofsecret$RUN"
IMAGE_APP="proof-exp-img-$RUN"
STACK="proof-exp-stack-$RUN"
BUILT_APP="proof-exp-git-$RUN"
STACK_MADE=0
PROJECTS=()
REMOTE=""

# on_runner SCRIPT: runs a shell snippet on the host that runs the exports.
on_runner() { if [ -n "$SSH_TARGET" ]; then host_ssh "$1"; else sh -c "$1"; fi; }

cleanup() {
  local p
  for p in ${PROJECTS[@]+"${PROJECTS[@]}"}; do
    on_runner "cd '$REMOTE/$p' && docker compose -p '$p' down -v --remove-orphans" >/dev/null 2>&1 || log "WARNING: compose project $p still present"
  done
  case "$REMOTE" in */proof-export.*) on_runner "rm -rf '$REMOTE'" ;; esac
  if [ "$STACK_MADE" = 1 ]; then api DELETE "/api/v1/apps/$STACK/compose"; fi
  delete_created_apps
}

export_app() {
  cli apps export "$1" --format compose --out "$WORK/$2" >"$WORK/cli.log" 2>&1 || die "export $1: $(tail -n 3 "$WORK/cli.log")"
}

# check_export APP LABEL: secret free and byte stable.
check_export() {
  export_app "$1" "$2"
  export_app "$1" "$2-again"
  if grep -rqF "$MARKER" "$WORK/$2"; then fail "$2: the export holds a secret value"; else pass "$2: no secret value in the export"; fi
  if diff -r "$WORK/$2" "$WORK/$2-again" >/dev/null; then pass "$2: second export is byte identical"; else fail "$2: second export differs"; fi
}

# run_export LABEL PORT: fills secrets, validates and starts the export in its own project.
run_export() {
  local project="proof-exp-$1-$RUN" code
  sed "s/CHANGE_ME/filled$RUN/g" "$WORK/$1/.env.example" >"$WORK/$1/.env"
  PROJECTS+=("$project")
  on_runner "mkdir -p '$REMOTE/$project'"
  tar -C "$WORK/$1" -cf - . | on_runner "tar -C '$REMOTE/$project' -xf -"
  if on_runner "cd '$REMOTE/$project' && docker compose -p '$project' config -q"; then pass "$1: compose config is valid"; else fail "$1: compose config failed"; return; fi
  if ! on_runner "cd '$REMOTE/$project' && docker compose -p '$project' up -d --wait --wait-timeout $WAIT"; then
    fail "$1: compose up --wait failed"
    return
  fi
  answers() { code="$(on_runner "curl -s -m 5 -o /dev/null -w '%{http_code}' http://127.0.0.1:$2/" || true)" && [ "$code" = 200 ]; }
  if wait_for 60 answers "$1" "$2"; then pass "$1: the export serves HTTP 200"; else fail "$1: HTTP $code"; fi
}

web_command() { printf '["sh", "-c", "echo ok > /tmp/index.html && exec httpd -f -p %s -h /tmp"]' "$1"; }

REMOTE="$(on_runner 'mktemp -d "${TMPDIR:-/tmp}/proof-export.XXXXXX"')"

create_app "$IMAGE_APP" "{\"name\":\"$IMAGE_APP\",\"image\":\"$BASE_IMAGE\",\"port\":$PORT_IMAGE,\"command\":$(web_command "$PORT_IMAGE"),\"env\":{\"PROOF_PLAIN\":\"hello\"},\"secret_env\":[\"PROOF_SECRET\"],\"secrets\":{\"PROOF_SECRET\":\"$MARKER\"}}"

api GET "/api/v1/apps/$STACK-web"
[ "$CODE" = 404 ] || die "refusing: $STACK-web already exists"
cat >"$WORK/compose.yaml" <<EOF
services:
  web:
    image: $BASE_IMAGE
    command: $(web_command "$PORT_STACK")
    ports: ["$PORT_STACK"]
    depends_on:
      db:
        condition: service_healthy
  db:
    image: postgres:16-alpine
    environment:
      POSTGRES_PASSWORD: $MARKER
    volumes: ["data:/var/lib/postgresql/data"]
    healthcheck:
      test: ["CMD", "pg_isready", "-U", "postgres"]
      interval: 5s
      retries: 20
volumes:
  data: {}
EOF
STACK_MADE=1
API_CONTENT_TYPE=application/yaml api POST "/api/v1/apps/$STACK/compose" "@$WORK/compose.yaml"
want "deploy stack" 200 201

create_app "$BUILT_APP" "{\"name\":\"$BUILT_APP\",\"image\":\"$BASE_IMAGE\",\"port\":80}"
api POST "/api/v1/apps/$BUILT_APP/builds" "$(jq -n --arg r "$PROOF_BUILD_REPO" --arg ref "${PROOF_BUILD_REF:-main}" '{repo_url: $r, ref: $ref, build: {type: "dockerfile"}}')"
want "trigger build" 200 201 202
built() { api GET "/api/v1/apps/$BUILT_APP" && [ "$CODE" = 200 ] && [ "$(jq -r .image "$WORK/body")" != "$BASE_IMAGE" ]; }
wait_for "$WAIT" built || die "the git build did not finish"

check_export "$IMAGE_APP" image
check_export "$STACK-web" stack
check_export "$BUILT_APP" git
run_export image "$PORT_IMAGE"
run_export stack "$PORT_STACK"
if grep -q "no registry reference" "$WORK/git/README.md"; then
  pass "git built app: the README says the image is only on the source server"
else
  fail "git built app: the README does not warn about the local image"
fi

for a in "$IMAGE_APP" "$STACK-web" "$BUILT_APP"; do
  api GET "/api/v1/apps/$a"
  if [ "$CODE" = 200 ] && [ "$(jq -r .suspended "$WORK/body")" = false ]; then pass "source app $a is still running"; else fail "source app $a: HTTP $CODE"; fi
done
exit "$FAIL"
