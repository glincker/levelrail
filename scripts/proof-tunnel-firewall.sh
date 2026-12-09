#!/usr/bin/env bash
# Real host proof for the Cloudflare tunnel firewall warning: remove the ufw rule that
# lets the connector network reach one host port, expect "degraded", put the rule back
# and expect "connected". The rule is restored on every exit.
#
# Required env: PROOF_HOST (ssh target with root, tunnel connected, ufw active),
#   PROOF_CONFIRM=firewall (a firewall rule is removed for a few minutes)
# Optional env: PROOF_PORT (default 8080), PROOF_REMOTE_CLI (signed in CLI command on
#   the host, default levelrail-cli), PROOF_NETWORK (default: name ending
#   cloudflared-edge), PROOF_WAIT_SECONDS (default 420, above the 5 minute probe interval)
# Usage: scripts/proof-tunnel-firewall.sh
set -euo pipefail

host="${PROOF_HOST:?set PROOF_HOST}"
[ "${PROOF_CONFIRM:-}" = firewall ] || { echo "set PROOF_CONFIRM=firewall: a ufw rule on $host is removed during the proof" >&2; exit 2; }
# shellcheck disable=SC2206
ssh_opts=(-o BatchMode=yes -o ConnectTimeout=15 -o ServerAliveInterval=30 ${PROOF_SSH_OPTS:-})
remote_env="$(printf 'PORT=%q CLI=%q NET=%q WAIT=%q' "${PROOF_PORT:-8080}" "${PROOF_REMOTE_CLI:-levelrail-cli}" "${PROOF_NETWORK:-}" "${PROOF_WAIT_SECONDS:-420}")"

# shellcheck disable=SC2087
ssh "${ssh_opts[@]}" "$host" "$remote_env bash -s" <<'REMOTE'
set -euo pipefail
log() { printf 'tunnel-proof: %s\n' "$*"; }
status() { eval "$CLI cloudflare-tunnel get" </dev/null 2>/dev/null; }
is() { status | grep -qE "^status: +$1"; }
# until_status WORD: prints the seconds it took, fails after WAIT.
until_status() {
	local start
	start="$(date +%s)"
	until is "$1"; do
		[ $(($(date +%s) - start)) -lt "$WAIT" ] || return 1
		sleep 10
	done
	echo $(($(date +%s) - start))
}

net="${NET:-$(docker network ls --format '{{.Name}}' | grep -i 'cloudflared-edge$' | head -1)}"
[ -n "$net" ] || { log "FAIL no connector network found"; exit 1; }
subnet="$(docker network inspect "$net" -f '{{(index .IPAM.Config 0).Subnet}}')"
is connected || { log "FAIL tunnel is not connected before the test"; status; exit 1; }
ufw status | grep -F "$subnet" | grep -q "^$PORT/tcp" || { log "FAIL no ufw rule for $subnet on port $PORT to remove"; exit 1; }

restore() { ufw allow from "$subnet" to any port "$PORT" proto tcp comment "tunnel connector network" >/dev/null; }
trap restore EXIT INT TERM HUP
ufw delete allow from "$subnet" to any port "$PORT" proto tcp >/dev/null
log "removed the rule for $subnet port $PORT"

failures=0
if took="$(until_status degraded)"; then
	log "PASS status turned degraded after ${took}s"
	status | sed 's/^/    /'
else
	log "FAIL status did not turn degraded within ${WAIT}s"
	failures=1
fi

restore
trap - EXIT INT TERM HUP
log "rule restored"
if took="$(until_status connected)"; then
	log "PASS status is connected again after ${took}s"
else
	log "FAIL status did not return to connected within ${WAIT}s"
	failures=1
fi
[ "$failures" -eq 0 ]
REMOTE
