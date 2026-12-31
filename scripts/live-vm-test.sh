#!/usr/bin/env bash
# Live test of the managed VM on a real Mac, in its own home folder. One line per step.
# Usage: scripts/live-vm-test.sh <cli-binary> <control-plane-linux-binary> [--extra]
set -u

CLI=${1:?usage: live-vm-test.sh <cli-binary> <control-plane-bin> [--extra]}
SERVER=${2:?pass a linux control plane binary}
EXTRA=${3:-}
[ "$(uname -s)" = Darwin ] || { echo "this test needs a Mac" >&2; exit 2; }
CLI=$(cd "$(dirname "$CLI")" && pwd)/$(basename "$CLI")
SERVER=$(cd "$(dirname "$SERVER")" && pwd)/$(basename "$SERVER")

# A VM or settings in the real home means a person uses this Mac for them: do not run beside it.
if "$CLI" vm status >/dev/null 2>&1; then
  echo "refusing: there is already a VM or VM settings in this home" >&2
  exit 2
fi

# The VM grows on this disk; a full one can damage it and everything else on the Mac.
MIN_FREE_GIB=${APP_LIVE_MIN_FREE_GIB:-20}
free_gib() { df -g /tmp | awk 'NR==2 {print $4}'; }
if [ "$(free_gib)" -lt "$MIN_FREE_GIB" ]; then
  echo "refusing: $(free_gib) GiB free, need $MIN_FREE_GIB (APP_LIVE_MIN_FREE_GIB)" >&2
  exit 2
fi
LOWEST=$(free_gib)
# Named only: they may belong to a run that is still going.
for old in /tmp/lrt.*; do
  [ -d "$old" ] && echo "note: folder of an earlier run: $old"
done

# Short, because unix socket paths under the Lima home have a small length limit.
ROOT=$(mktemp -d /tmp/lrt.XXXXXX) || exit 2
FAILED=0
DASH=${APP_LIVE_DASHBOARD_PORT:-28080}
INGRESS=${APP_LIVE_INGRESS_PORT:-28880}
PASSWORD=$(openssl rand -hex 16)

run() {
  env -i HOME="$ROOT/home" PATH=/usr/bin:/bin:/usr/sbin:/sbin TERM="${TERM:-xterm}" TMPDIR="$ROOT/tmp" \
    LEVELRAIL_NO_BROWSER=1 APP_ADMIN_PASSWORD="$PASSWORD" "$CLI" "$@"
}

refused() { ! run "$@"; }

step() {
  local name=$1 start code
  shift
  start=$(date +%s)
  "$@" >"$ROOT/log/$name.log" 2>&1
  code=$?
  [ "$(free_gib)" -lt "$LOWEST" ] && LOWEST=$(free_gib)
  if [ "$code" = 0 ]; then
    echo "ok   $name $(($(date +%s) - start))s"
  else
    echo "FAIL $name $(($(date +%s) - start))s exit $code"
    tail -n 8 "$ROOT/log/$name.log" | sed 's/^/     /'
    FAILED=1
  fi
  return "$code"
}

cleanup() {
  trap - EXIT INT TERM
  run vm destroy --yes >/dev/null 2>&1
  # Only the folder this run made.
  case "$ROOT" in /tmp/lrt.*) rm -rf "$ROOT" ;; esac
}
trap cleanup EXIT
trap 'exit 130' INT TERM

mkdir -p "$ROOT/home" "$ROOT/tmp" "$ROOT/log" "$ROOT/site"
echo '<h1>live test</h1>' >"$ROOT/site/index.html"

export_and_import() {
  local out sum
  out=$(run vm export "$ROOT/backup.tar") || return
  printf '%s\n' "$out"
  sum=$(shasum -a 256 "$ROOT/backup.tar" | cut -d' ' -f1)
  run vm import --yes --sha256 "$sum" "$ROOT/backup.tar" || return
  # Flags after the file name must work too.
  run vm import "$ROOT/backup.tar" --yes --sha256 "$sum"
}

config_apply() {
  run vm config apply --yes --sha256 "$(shasum -a 256 "$ROOT/team.json" | cut -d' ' -f1)" "$ROOT/team.json"
}

step help run vm help
step init run vm init --yes --control-plane-bin "$SERVER" --dashboard-port "$DASH" --ingress-port "$INGRESS" || exit 1
step status run vm status
step login run vm login
step whoami run whoami --profile this-mac
step static-app run up "$ROOT/site" --profile this-mac
step database run databases create --name livedb --engine postgres --profile this-mac
step export-import export_and_import
step stop run vm stop
step start run vm start

if [ "$EXTRA" = --extra ]; then
  step upgrade run vm upgrade --control-plane-bin "$SERVER"
  step recover run vm recover
  step restart run vm restart
  step recreate-refused refused vm recreate --yes
  step reclaim run vm reclaim
  step share-add run vm share add "$ROOT/site"
  step docker-socket-on run vm set docker-socket on
  step docker-socket-off run vm set docker-socket off
  step top run vm top
  step speed run vm speed
  step os-updates run vm os-updates status
  step config-export run vm config export "$ROOT/team.json"
  step config-apply config_apply
  step clean run vm clean --yes
  echo "by hand: killed upgrade then recover, Lima from a package manager, start with Wi-Fi off, sleep during setup, proxy and certificate, vm autostart (spare account)"
fi

step destroy run vm destroy --yes
echo "lowest free disk seen: $LOWEST GiB"
exit "$FAILED"
