#!/usr/bin/env bash
# Real host upgrade proof: install a released version, run apps on it, upgrade to a
# candidate binary with install.sh and check that nothing was lost. The host's current
# instance is set aside first and put back on every exit.
#
# Required env: PROOF_HOST (ssh target with root), PROOF_BINARY (linux candidate binary,
#   see scripts/build-linux.sh), PROOF_BASE_DOMAIN (wildcard DNS pointing at the host),
#   PROOF_CONFIRM=upgrade (the control plane is stopped while the proof runs)
# Optional env: PROOF_FROM (release tag, default newest), PROOF_WAIT_SECONDS (default 180),
#   PROOF_APP_IMAGE (default nginx:1.29-alpine), PROOF_SSH_OPTS
# Usage: scripts/proof-upgrade-host.sh
set -euo pipefail
cd "$(dirname "$0")/.."

host="${PROOF_HOST:?set PROOF_HOST}"
binary="${PROOF_BINARY:?set PROOF_BINARY}"
base="${PROOF_BASE_DOMAIN:?set PROOF_BASE_DOMAIN}"
[ "${PROOF_CONFIRM:-}" = upgrade ] || { echo "set PROOF_CONFIRM=upgrade: the control plane on $host is stopped during the proof" >&2; exit 2; }
[ -f "$binary" ] || { echo "PROOF_BINARY not found: $binary" >&2; exit 2; }
from="${PROOF_FROM:-$(git tag --list 'v[0-9]*' --sort=-v:refname | grep -v -- '-' | head -1)}"
# shellcheck disable=SC2206
ssh_opts=(-o BatchMode=yes -o ConnectTimeout=15 ${PROOF_SSH_OPTS:-})

run="up-$(date +%Y%m%d-%H%M%S)"
dir="/root/lr-proof/$run"
ssh "${ssh_opts[@]}" "$host" "mkdir -p '$dir' && chmod 700 '$dir'"
scp -q "${ssh_opts[@]}" "$binary" "$host:$dir/candidate"
scp -q "${ssh_opts[@]}" install.sh "$host:$dir/install.sh"

remote_env="$(printf 'DIR=%q FROM=%q BASE=%q WAIT=%q IMAGE=%q' "$dir" "$from" "$base" "${PROOF_WAIT_SECONDS:-180}" "${PROOF_APP_IMAGE:-nginx:1.29-alpine}")"

# shellcheck disable=SC2087
ssh "${ssh_opts[@]}" "$host" "$remote_env bash -s" <<'REMOTE'
set -euo pipefail
data=/var/lib/levelrail-data
bin=/usr/local/bin/levelrail
dropin=/etc/systemd/system/levelrail.service.d/zz-upgrade-proof.conf
units="levelrail-http.socket levelrail-https.socket levelrail.service"
api=http://127.0.0.1:8080
repo=https://github.com/glincker/levelrail/releases/download
failures=0
moved=0
probe_pid=""
cd "$DIR"

log() { printf 'upgrade-proof: %s\n' "$*"; }
pass() { log "PASS $*"; }
fail() { log "FAIL $*"; failures=$((failures + 1)); }
ms() { date +%s%3N; }

# wait_until SECONDS COMMAND...: polls once a second.
wait_until() {
	local end=$(($(date +%s) + $1))
	shift
	until "$@" >/dev/null 2>&1; do
		[ "$(date +%s)" -lt "$end" ] || return 1
		sleep 1
	done
}
healthy() { [ "$(curl -s -o /dev/null -w '%{http_code}' $api/healthz)" = 200 ]; }
code_of() { curl -sk -o /dev/null -w '%{http_code}' --max-time 30 --resolve "$1:443:127.0.0.1" "https://$1/" || true; }
serves() { [ "$(code_of "$1")" = 200 ]; }
# wake_ms HOST: time from one request until the first 200, polled every 100ms.
wake_ms() {
	local start end
	start="$(ms)"
	end=$(($(date +%s) + WAIT))
	until serves "$1"; do
		[ "$(date +%s)" -lt "$end" ] || return 1
		sleep 0.1
	done
	echo $(($(ms) - start))
}
containers_of() { docker ps -q --no-trunc --filter "name=^/$1-" | sort | tr '\n' ' '; }
asleep() { [ -z "$(containers_of "$1")" ]; }
running() { ! asleep "$1"; }
cli() { HOME="$DIR/home" "$DIR/cli" "$@"; }

restore() {
	set +e
	[ -n "$probe_pid" ] && kill "$probe_pid" 2>/dev/null
	rm -rf "$DIR/home" "$DIR/auth.json" "$DIR/cookies" "$DIR/token" "$DIR/curl.cfg"
	[ "$moved" = 1 ] || return 0
	log "restoring the original instance"
	systemctl stop $units
	rm -f "$dropin"
	for app in up-plain up-sleep up-stack-web up-stack-api; do
		docker ps -aq --filter "name=^/$app-" | xargs -r docker rm -f >/dev/null
	done
	[ -d "$data" ] && mv "$data" "$DIR/proof-data"
	mv "$DIR/original-data" "$data"
	install -m 755 "$DIR/original-binary" "$bin"
	systemctl daemon-reload
	systemctl start levelrail.service
	if wait_until "$WAIT" healthy; then log "original instance is healthy again"; else log "FAIL original instance did not come back, data is in $data"; fi
}
trap restore EXIT INT TERM HUP

log "downloading $FROM"
curl -fsSL -o levelrail-linux-amd64 "$repo/$FROM/levelrail-linux-amd64"
curl -fsSL -o levelrail-cli-linux-amd64 "$repo/$FROM/levelrail-cli-linux-amd64"
curl -fsSL -o checksums.txt "$repo/$FROM/checksums.txt"
sha256sum --ignore-missing --quiet -c checksums.txt
install -m 755 levelrail-cli-linux-amd64 cli
chmod 755 candidate

log "setting the current instance aside"
cp -p "$bin" original-binary
systemctl stop $units
tar -C "$(dirname "$data")" -czf original-data.tar.gz "$(basename "$data")"
chmod 600 original-data.tar.gz
mv "$data" original-data
moved=1

password="$(head -c 24 /dev/urandom | base64 | tr -d '/+=')"
(umask 077; printf '[Service]\nEnvironment=APP_ADMIN_USERNAME=admin\nEnvironment=APP_ADMIN_PASSWORD=%s\n' "$password" >"$dropin")
(umask 077; printf '{"username":"admin","password":"%s"}' "$password" >auth.json)
mkdir -p "$data" home
install -m 755 levelrail-linux-amd64 "$bin"
systemctl daemon-reload
systemctl start levelrail.service
wait_until "$WAIT" healthy || { fail "$FROM did not become healthy"; exit 1; }
log "running $($bin --version)"

curl -fsS -c cookies -H 'Content-Type: application/json' -d @auth.json "$api/api/v1/auth/login" >/dev/null
(umask 077; curl -fsS -b cookies -H 'Content-Type: application/json' -d '{"name":"upgrade-proof","abilities":["root"]}' \
	"$api/api/v1/auth/tokens" | sed -n 's/.*"token":"\([^"]*\)".*/\1/p' >token)
[ -s token ] || { fail "could not mint a token on $FROM"; exit 1; }
cli auth login --with-token <token >/dev/null 2>&1

plain="up-plain.$BASE"
sleeper="up-sleep.$BASE"
for app in up-plain up-sleep; do
	cli apps create --name "$app" --image "$IMAGE" --port 80 >/dev/null 2>&1
	cli apps domains add "$app" "$app.$BASE" >/dev/null 2>&1
done
for host in "$plain" "$sleeper"; do
	wait_until "$WAIT" serves "$host" || { fail "$host never answered on $FROM (last code $(code_of "$host"))"; exit 1; }
done
cli apps sleep enable up-sleep --after 30m >/dev/null
cli apps sleep now up-sleep >/dev/null
wait_until "$WAIT" asleep up-sleep || fail "up-sleep did not go to sleep on $FROM"
plain_before="$(containers_of up-plain)"
[ -n "$plain_before" ] || { fail "up-plain has no container on $FROM"; exit 1; }
printf 'services:\n  web:\n    image: %s\n    ports: ["80"]\n    depends_on: [api]\n  api:\n    image: %s\n    ports: ["80"]\n' "$IMAGE" "$IMAGE" >stack.yaml
stacked="up-stack.$BASE"
cli compose deploy up-stack -f stack.yaml >/dev/null 2>&1
cli apps domains add up-stack-web "$stacked" >/dev/null 2>&1
wait_until "$WAIT" serves "$stacked" || { fail "$stacked never answered on $FROM (last code $(code_of "$stacked"))"; exit 1; }
cli apps sleep enable up-stack-web --after 30m >/dev/null
cli apps sleep now up-stack-web >/dev/null
wait_until "$WAIT" asleep up-stack-web || fail "up-stack did not go to sleep on $FROM"
sleep 5
stack_before="$(containers_of up-stack-api)"
log "seeded: up-plain running, up-sleep asleep, up-stack asleep (api $([ -n "$stack_before" ] && echo running || echo stopped))"

: >probe.log
(while :; do
	printf '%s %s\n' "$(ms)" "$(code_of "$plain")" >>probe.log
	sleep 0.5
done) &
probe_pid=$!

log "upgrading with the candidate"
since="$(date '+%Y-%m-%d %H:%M:%S')"
started="$(ms)"
if LEVELRAIL_BINARY_FILE="$DIR/candidate" bash install.sh upgrade >upgrade.log 2>&1; then
	pass "install.sh upgrade finished in $((($(ms) - started) / 1000))s"
else
	fail "install.sh upgrade failed"
	tail -20 upgrade.log
	exit 1
fi
wait_until "$WAIT" healthy && pass "control plane healthy on $($bin --version)" || fail "control plane not healthy after upgrade"
[ "$($bin --version)" = "$("$DIR/candidate" --version)" ] && pass "installed version is the candidate" || fail "installed version is not the candidate"
wait_until "$WAIT" serves "$plain" && pass "up-plain answers after upgrade" || fail "up-plain does not answer (code $(code_of "$plain"))"
sleep 5
kill "$probe_pid" 2>/dev/null || true
probe_pid=""
# Longest gap from a first failed probe to the next good one.
log "up-plain unavailable for about $(awk '$2!=200{if(!s)s=$1; next} s{if($1-s>m)m=$1-s; s=0} END{printf "%.1f", m/1000}' probe.log)s ($(awk '$2!=200' probe.log | wc -l) of $(wc -l <probe.log) probes failed)"

[ "$(containers_of up-plain)" = "$plain_before" ] && pass "up-plain container was not recreated" || fail "up-plain container changed during upgrade"
list="$(cli apps list --json)"
for app in up-plain up-sleep; do
	grep -q "\"$app\"" <<<"$list" && pass "$app still listed" || fail "$app missing after upgrade"
done
asleep up-sleep && pass "up-sleep stayed asleep" || fail "up-sleep woke by itself during the upgrade"
asleep up-plain && fail "up-plain was put to sleep by the upgrade" || pass "up-plain was not put to sleep"

asleep up-stack-web && pass "up-stack web stayed asleep" || fail "up-stack web woke by itself during the upgrade"
[ "$(containers_of up-stack-api)" = "$stack_before" ] && pass "up-stack api unchanged" || fail "up-stack api changed during upgrade"
if took="$(wake_ms "$stacked")"; then
	pass "stack wake after upgrade took ${took}ms"
else
	fail "stack wake after upgrade never answered (code $(code_of "$stacked"))"
fi
wait_until "$WAIT" running up-stack-api && pass "up-stack api is running after the wake" || fail "up-stack api is not running after the wake"

for round in first second; do
	asleep up-sleep || { cli apps sleep now up-sleep >/dev/null && wait_until "$WAIT" asleep up-sleep; }
	sleep 3
	if took="$(wake_ms "$sleeper")"; then
		pass "$round wake after upgrade took ${took}ms"
	else
		fail "$round wake after upgrade never answered (code $(code_of "$sleeper"))"
	fi
done

# connects_across_cycle: new TCP connections one client needed while up-sleep slept and woke (1 = never dropped).
connects_across_cycle() {
	curl -sk --rate 30/m --resolve "$plain:443:127.0.0.1" -o /dev/null -w '%{num_connects}\n' "https://$plain/?n=[1-30]" >connects.log &
	local client=$!
	sleep 8
	cli apps sleep now up-sleep >/dev/null
	wait_until "$WAIT" asleep up-sleep
	sleep 8
	wake_ms "$sleeper" >/dev/null
	wait "$client" || true
	awk '{n+=$1} END{print n+0}' connects.log
}
if "$bin" --version >/dev/null && cli settings runtime get ingress.stable_sleep_routes >/dev/null 2>&1; then
	log "setting off: client reconnected $(($(connects_across_cycle) - 1)) time(s) across a sleep and wake"
	cli settings runtime set ingress.stable_sleep_routes true >/dev/null
	sleep 10
	reconnects=$(($(connects_across_cycle) - 1))
	[ "$reconnects" -eq 0 ] && pass "stable routes: connection survived a sleep and wake" || fail "stable routes: client reconnected $reconnects time(s)"
	wait_until "$WAIT" serves "$sleeper" && pass "stable routes: up-sleep answers" || fail "stable routes: up-sleep does not answer (code $(code_of "$sleeper"))"
fi

# Tamper check against a real engine: a dropped binary, a symlink to it and an edited system file.
target="$(containers_of up-plain | awk '{print $1}')"
docker exec "$target" sh -c 'cp /bin/busybox /tmp/dropped && chmod 755 /tmp/dropped && ln -s /tmp/dropped /usr/local/bin/planted-link && echo x >>/etc/passwd'
# The API, not the CLI: the CLI here is the old release's. The token stays out of the process list.
(umask 077; printf 'header = "Authorization: Bearer %s"\n' "$(cat token)" >curl.cfg)
curl -fsS -K curl.cfg "$api/api/v1/apps/up-plain/container-changes" >changes.json || fail "container-changes request failed"
for path in /tmp/dropped /usr/local/bin/planted-link /etc/passwd; do
	grep -q "\"$path\"" changes.json && pass "container-changes reports $path" || fail "container-changes missed $path"
done

# Request inspector through the real ingress: capture, masking, replay, then discard.
capture="$api/api/v1/apps/up-plain/request-capture"
marker="marker$(date +%s%N)"
curl -fsS -K curl.cfg -X POST "$capture" >/dev/null || fail "request capture did not start"
curl -sk -o /dev/null --resolve "$plain:443:127.0.0.1" -H "X-Api-Key: $marker-header" \
	--data "password=$marker-body&note=kept" "https://$plain/inspect-me?token=$marker-query"
upgrade_code="$(curl -sk -o /dev/null -w '%{http_code}' --http1.1 --max-time 10 --resolve "$plain:443:127.0.0.1" \
	-H 'Connection: Upgrade' -H 'Upgrade: websocket' "https://$plain/")"
[ "$upgrade_code" != 000 ] && [ "$upgrade_code" -lt 500 ] && pass "upgrade request passes while capturing ($upgrade_code)" || fail "upgrade request while capturing: $upgrade_code"
curl -fsS -K curl.cfg "$capture" >capture.json || fail "request capture list failed"
rid="$(grep -o '"id":"[^"]*","at":"[^"]*","method":"POST"' capture.json | head -1 | cut -d'"' -f4)"
if [ -n "$rid" ]; then
	pass "captured the POST through the ingress"
	curl -fsS -K curl.cfg "$capture/requests/$rid" >captured.json || fail "captured request show failed"
	cat capture.json captured.json | grep -qE "$marker-(header|body|query)" && fail "a secret value is not masked" || pass "header, body and query secrets are masked"
	grep -q 'kept' captured.json && pass "ordinary body fields stay readable" || fail "captured body is missing"
	curl -sS -K curl.cfg -X POST "$capture/requests/$rid/replay" >replay.json || fail "replay request failed"
	grep -q '"status":404' replay.json && grep -q 'nginx' replay.json && pass "replay reached the app" || { fail "replay did not reach the app"; head -c 300 replay.json; }
else
	fail "the POST was not captured"
	head -c 300 capture.json
fi
curl -fsS -K curl.cfg -X DELETE "$capture" >/dev/null || fail "request capture did not stop"
curl -fsS -K curl.cfg "$api/api/v1/apps/up-plain/bad-release" >badrelease.json || fail "bad-release request failed"
grep -q '"releases"' badrelease.json && pass "release finder answers: $(head -c 200 badrelease.json)" || fail "release finder returned no releases field"
rm -f curl.cfg capture.json captured.json
serves "$plain" && pass "app serves after the capture" || fail "app does not serve after the capture"

errors="$(journalctl -u levelrail --since "$since" --no-pager | grep -cE 'panic:|level=ERROR' || true)"
log "journal since upgrade: $errors error or panic lines"
journalctl -u levelrail --since "$since" --no-pager | grep -E 'panic:|level=ERROR' | cut -c1-220 | head -8 || true

log "$failures failure(s), logs kept in $DIR"
[ "$failures" -eq 0 ]
REMOTE
