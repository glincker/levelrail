#!/usr/bin/env bash
# Real host proof for nap mode: pause and wake, memory release with and without swap and
# cgroup access, restarts and delete while napping, and the waking screen choices. The
# host's current instance is set aside first and put back on every exit.
#
# Required env: PROOF_HOST (ssh target with root), PROOF_BINARY (linux candidate binary,
#   see scripts/build-linux.sh), PROOF_CLI (linux CLI binary), PROOF_BASE_DOMAIN (wildcard
#   DNS pointing at the host), PROOF_CONFIRM=sleep (the control plane and Docker restart,
#   and a temporary swap file is added when the host has no swap)
# Optional env: PROOF_WAIT_SECONDS (default 180), PROOF_APP_MB (default 150),
#   PROOF_SWAP_MB (default 1024), PROOF_APP_IMAGE (default python:3.13-alpine), PROOF_SSH_OPTS
# Usage: scripts/proof-sleep-host.sh
set -euo pipefail
cd "$(dirname "$0")/.."

host="${PROOF_HOST:?set PROOF_HOST}"
binary="${PROOF_BINARY:?set PROOF_BINARY}"
clibin="${PROOF_CLI:?set PROOF_CLI}"
base="${PROOF_BASE_DOMAIN:?set PROOF_BASE_DOMAIN}"
[ "${PROOF_CONFIRM:-}" = sleep ] || { echo "set PROOF_CONFIRM=sleep: the control plane and Docker on $host restart during the proof" >&2; exit 2; }
[ -f "$binary" ] && [ -f "$clibin" ] || { echo "PROOF_BINARY or PROOF_CLI not found" >&2; exit 2; }
# shellcheck disable=SC2206
ssh_opts=(-o BatchMode=yes -o ConnectTimeout=15 -o ServerAliveInterval=30 ${PROOF_SSH_OPTS:-})

run="sleep-$(date +%Y%m%d-%H%M%S)"
dir="/root/lr-proof/$run"
ssh "${ssh_opts[@]}" "$host" "mkdir -p '$dir' && chmod 700 '$dir'"
scp -q "${ssh_opts[@]}" "$binary" "$host:$dir/candidate"
scp -q "${ssh_opts[@]}" "$clibin" "$host:$dir/cli"

remote_env="$(printf 'DIR=%q BASE=%q WAIT=%q APP_MB=%q SWAP_MB=%q IMAGE=%q' "$dir" "$base" "${PROOF_WAIT_SECONDS:-180}" "${PROOF_APP_MB:-150}" "${PROOF_SWAP_MB:-1024}" "${PROOF_APP_IMAGE:-python:3.13-alpine}")"

# shellcheck disable=SC2087
ssh "${ssh_opts[@]}" "$host" "$remote_env bash -s" <<'REMOTE'
set -euo pipefail
data=/var/lib/levelrail-data
bin=/usr/local/bin/levelrail
dropdir=/etc/systemd/system/levelrail.service.d
authdrop=$dropdir/zz-sleep-proof.conf
cgdrop=$dropdir/zz-sleep-proof-cgroups.conf
units="levelrail-http.socket levelrail-https.socket levelrail.service"
api=http://127.0.0.1:8080
failures=0
moved=0
swapfile=""
cd "$DIR"

log() { printf 'sleep-proof: %s\n' "$*"; }
pass() { log "PASS $*"; }
fail() { log "FAIL $*"; failures=$((failures + 1)); }
ms() { date +%s%3N; }
wait_until() {
	local end=$(($(date +%s) + $1))
	shift
	until "$@" >/dev/null 2>&1; do
		[ "$(date +%s)" -lt "$end" ] || return 1
		sleep 1
	done
}
healthy() { [ "$(curl -s -o /dev/null -w '%{http_code}' $api/healthz)" = 200 ]; }
site="napweb.$BASE"
app=nap-web
# request METHOD ACCEPT: prints "code seconds", body goes to body.txt.
request() { curl -skL -A "Mozilla/5.0 (X11; Linux x86_64) sleep-proof" -o body.txt -w '%{http_code} %{time_total}' --max-time 60 -X "$1" -H "Accept: $2" --resolve "$site:443:127.0.0.1" "https://$site/" || true; }
serves() { [ "$(request GET '*/*' | cut -d' ' -f1)" = 200 ] && grep -q proof-ok body.txt; }
cid() { docker ps -aq --no-trunc --filter "name=^/$app-" | head -1; }
state() {
	local id
	id="$(cid)"
	[ -n "$id" ] && docker inspect -f '{{.State.Status}}' "$id" 2>/dev/null || echo gone
}
paused() { [ "$(state)" = paused ]; }
running() { [ "$(state)" = running ]; }
gone() { [ -z "$(cid)" ]; }
mem_mb() {
	local f="/sys/fs/cgroup/system.slice/docker-$(cid).scope/memory.current"
	[ -r "$f" ] && echo $(($(cat "$f") / 1048576)) || echo "?"
}
cli() { HOME="$DIR/home" "$DIR/cli" "$@"; }
# nap: puts the app to sleep once it serves, and waits for the pause.
nap() {
	wait_until "$WAIT" serves || return 1
	cli apps sleep now "$app" >/dev/null && wait_until "$WAIT" paused
}
enable() { cli apps sleep enable "$app" --after 30m --mode nap --waking-screen "$1" >/dev/null; }
reclaim_warning() { cli apps sleep status "$app" --json | grep -q nap_reclaim_unavailable; }
restart_plane() {
	systemctl daemon-reload
	systemctl restart levelrail.service
	wait_until "$WAIT" healthy
}
# woke LABEL: one page load against the napping app must be answered by the app.
woke() {
	local out code secs
	out="$(request GET text/html)"
	code="${out% *}"
	secs="${out#* }"
	if [ "$code" = 200 ] && grep -q proof-ok body.txt; then
		pass "$1: page load answered by the app in ${secs}s"
	else
		fail "$1: page load got $code after ${secs}s"
		wait_until "$WAIT" serves || fail "$1: app never came back"
	fi
}

restore() {
	set +e
	rm -rf "$DIR/home" "$DIR/auth.json" "$DIR/cookies" "$DIR/token"
	if [ "$moved" = 1 ]; then
		log "restoring the original instance"
		systemctl stop $units
		rm -f "$authdrop" "$cgdrop"
		docker ps -aq --filter "name=^/$app-" | xargs -r docker rm -f >/dev/null
		[ -d "$data" ] && mv "$data" "$DIR/proof-data"
		mv "$DIR/original-data" "$data"
		install -m 755 "$DIR/original-binary" "$bin"
		systemctl daemon-reload
		systemctl start levelrail.service
		if wait_until "$WAIT" healthy; then log "original instance is healthy again"; else log "FAIL original instance did not come back, data is in $data"; fi
	fi
	if [ -n "$swapfile" ]; then
		swapoff "$swapfile" && rm -f "$swapfile" && log "temporary swap removed"
	fi
}
trap restore EXIT INT TERM HUP

chmod 755 candidate cli
docker pull -q "$IMAGE" >/dev/null

log "setting the current instance aside"
cp -p "$bin" original-binary
systemctl stop $units
tar -C "$(dirname "$data")" -czf original-data.tar.gz "$(basename "$data")"
chmod 600 original-data.tar.gz
mv "$data" original-data
moved=1

password="$(head -c 24 /dev/urandom | base64 | tr -d '/+=')"
(umask 077; printf '[Service]\nEnvironment=APP_ADMIN_USERNAME=admin\nEnvironment=APP_ADMIN_PASSWORD=%s\n' "$password" >"$authdrop")
(umask 077; printf '{"username":"admin","password":"%s"}' "$password" >auth.json)
mkdir -p "$data" home
install -m 755 candidate "$bin"
systemctl daemon-reload
systemctl start levelrail.service
wait_until "$WAIT" healthy || { fail "candidate did not become healthy"; exit 1; }
log "running $($bin --version)"

curl -fsS -c cookies -H 'Content-Type: application/json' -d @auth.json "$api/api/v1/auth/login" >/dev/null
(umask 077; curl -fsS -b cookies -H 'Content-Type: application/json' -d '{"name":"sleep-proof","abilities":["root"]}' \
	"$api/api/v1/auth/tokens" | sed -n 's/.*"token":"\([^"]*\)".*/\1/p' >token)
[ -s token ] || { fail "could not mint a token"; exit 1; }
cli auth login --with-token <token >/dev/null 2>&1

cat >stack.yaml <<YAML
services:
  web:
    image: $IMAGE
    ports: ["8000"]
    command:
      - python
      - -u
      - -c
      - |
        import os, signal
        from http.server import BaseHTTPRequestHandler as H, ThreadingHTTPServer as S
        signal.signal(signal.SIGTERM, lambda *a: os._exit(0))
        hold = bytearray(b"x") * ($APP_MB * 1024 * 1024)
        class A(H):
            def do_GET(s):
                s.send_response(200); s.send_header("Content-Length", "8"); s.end_headers(); s.wfile.write(b"proof-ok")
            def do_POST(s):
                s.rfile.read(int(s.headers.get("Content-Length", 0))); s.do_GET()
        S(("", 8000), A).serve_forever()
YAML
cli compose deploy nap -f stack.yaml >/dev/null
cli apps domains add "$app" "$site" >/dev/null
wait_until "$WAIT" serves || { fail "$site never answered"; exit 1; }
sleep 5
log "app is up using $(mem_mb) MB"
enable auto

proven() {
	python3 - "$data/levelrail.db" <<'PY'
import sqlite3, sys
db = sqlite3.connect("file:%s?mode=ro" % sys.argv[1], uri=True)
rows = db.execute("select * from app_proven_releases").fetchall()
print("sleep-proof: proven release rows:", [[str(v)[:12] for v in r] for r in rows])
PY
}
proven
log "case: deep sleep wake right after the first deploy"
cli apps sleep enable "$app" --after 30m --mode deep --waking-screen never >/dev/null
for round in first second; do
	wait_until "$WAIT" serves || fail "deep $round: app not serving"
	cli apps sleep now "$app" >/dev/null && wait_until "$WAIT" gone || fail "deep $round: container was not removed"
	woke "deep $round wake"
done
proven
enable auto

if [ -z "$(swapon --noheadings --show=NAME)" ]; then
	log "case: no swap, standard service sandbox"
	reclaim_warning && pass "status warns that memory cannot be released" || fail "no warning without swap"
	nap || { fail "app did not pause"; exit 1; }
	sleep 10
	log "napping uses $(mem_mb) MB"
	woke "no swap"
	swapfile=/var/tmp/sleep-proof.swap
	fallocate -l "${SWAP_MB}M" "$swapfile" && chmod 600 "$swapfile" && mkswap -q "$swapfile" && swapon "$swapfile"
	log "added ${SWAP_MB} MB of temporary swap"
	restart_plane || fail "control plane unhealthy after restart"
fi

log "case: swap, standard service sandbox (cgroups read only)"
reclaim_warning && pass "status warns that memory cannot be released" || fail "no warning with read only cgroups"
nap || { fail "app did not pause"; exit 1; }
sleep 10
log "napping uses $(mem_mb) MB"
woke "sandboxed"

log "case: swap and cgroup access"
printf '[Service]\nProtectControlGroups=no\n' >"$cgdrop"
restart_plane || fail "control plane unhealthy after restart"
reclaim_warning && fail "warning still shown with cgroup access" || pass "no memory warning with cgroup access"
wait_until "$WAIT" serves
before="$(mem_mb)"
nap || { fail "app did not pause"; exit 1; }
sleep 20
after="$(mem_mb)"
log "memory ${before} MB running, ${after} MB napping"
[ "$after" != "?" ] && [ "$before" != "?" ] && [ "$after" -lt $((before / 2)) ] && pass "nap released memory" || fail "nap did not release memory"
woke "after release"

log "case: wake while memory is still being released"
nap || fail "app did not pause"
woke "mid release"

log "case: control plane restart while napping"
nap || fail "app did not pause"
id_before="$(cid)"
restart_plane || fail "control plane unhealthy after restart"
sleep 10
paused && pass "app stayed napping" || fail "app is $(state) after the restart"
woke "after control plane restart"
[ "$(cid)" = "$id_before" ] && pass "same container resumed" || fail "container was replaced"

log "case: Docker restart while napping"
nap || fail "app did not pause"
systemctl restart docker
wait_until "$WAIT" healthy || { systemctl start levelrail.service; wait_until "$WAIT" healthy || fail "control plane unhealthy after Docker restart"; }
sleep 15
log "after Docker restart the container is $(state)"
woke "after Docker restart"

log "case: waking screen never"
enable never
nap || fail "app did not pause"
out="$(request POST application/json)"
[ "${out% *}" = 200 ] && grep -q proof-ok body.txt && pass "POST waited for the app (${out#* }s)" || fail "POST got ${out% *}"

log "case: waking screen always"
enable always
nap || fail "app did not pause"
out="$(request GET text/html)"
if grep -q proof-ok body.txt; then fail "browser got the app instead of the waking page"; else pass "browser got the waking page (code ${out% *})"; fi
wait_until "$WAIT" serves && pass "app serves after the waking page" || fail "app never came back"

log "case: delete while napping"
enable auto
nap || fail "app did not pause"
started="$(ms)"
cli apps delete "$app" --yes >/dev/null || fail "delete command failed"
log "delete of a napping app took $(($(ms) - started))ms"
wait_until "$WAIT" gone && pass "paused container was removed" || fail "container is still $(state)"

log "journal error lines:"
journalctl -u levelrail --since "-15 min" --no-pager | grep -E 'panic:|level=ERROR' | cut -c1-220 | head -8 || true
log "$failures failure(s), logs kept in $DIR"
[ "$failures" -eq 0 ]
REMOTE
