#!/usr/bin/env bash
# Validates the decision engine on a systemd host: upgrade safety, engine served
# decisions, engine off fallback and ingress socket ownership. Runs as root on the
# host, or over ssh from your machine when SSH_TARGET is set.
#
# Usage: scripts/validate-engine-host.sh <command>
#   backup <dir>         stop the service, archive data and binaries, start it
#   snapshot             record running containers and app placement
#   verify               fail if a snapshotted container restarted or an app moved
#   engine-status        print the engine status JSON
#   ports                fail if the engine process holds an ingress port
#   restart              restart the service, check readiness, ports and the journal
#   node-up | node-down  add or remove a temporary second node on this host
#   spread               dry run placement of several apps across the nodes
#   probe | probe-clean  create a test app and check it deploys, or remove it
#   engine-off           disable the engine, check a deploy, status and startup log warnings
#   engine-on            remove the override and wait for the engine
#   cleanup              remove the probe app, the temporary node and the override
#
# A root API token (LEVELRAIL_TOKEN or the CLI credentials file) is needed for
# the node commands. node-up needs the agent binary at AGENT_BIN on the host.
set -euo pipefail

VARS="CLI SERVICE DATA_DIR BIN_DIR AGENT_BIN AGENT_ADDR WORK_DIR NODE_NAME NODE_REGION NODE_ZONE NODE_PROVIDER AGENT_CPU_QUOTA PROBE_APP PROBE_IMAGE PROBE_PORT SPREAD_COUNT WAIT_SECONDS INGRESS_PORTS IGNORE_CONTAINERS API_URL LEVELRAIL_TOKEN"

if [ -n "${SSH_TARGET:-}" ]; then
	# Values travel on stdin so the token never shows in a process list.
	{
		for v in $VARS; do
			if [ -n "${!v:-}" ]; then printf 'export %s=%q\n' "$v" "${!v}"; fi
		done
		cat "$0"
	} | ssh -o BatchMode=yes "$SSH_TARGET" "env -u SSH_TARGET bash -s -- $(printf '%q ' "$@")"
	exit $?
fi

CLI="${CLI:-levelrail-cli}"
SERVICE="${SERVICE:-levelrail}"
DATA_DIR="${DATA_DIR:-/var/lib/levelrail-data}"
BIN_DIR="${BIN_DIR:-/usr/local/bin}"
WORK_DIR="${WORK_DIR:-/var/tmp/engine-validate}"
AGENT_BIN="${AGENT_BIN:-$WORK_DIR/levelrail-agent}"
NODE_NAME="${NODE_NAME:-validate-node}"
NODE_REGION="${NODE_REGION:-validate-region}"
NODE_ZONE="${NODE_ZONE:-validate-zone}"
NODE_PROVIDER="${NODE_PROVIDER:-validate-provider}"
AGENT_CPU_QUOTA="${AGENT_CPU_QUOTA:-30%}"
PROBE_APP="${PROBE_APP:-}"
PROBE_IMAGE="${PROBE_IMAGE:-traefik/whoami:v1.11.0}"
PROBE_PORT="${PROBE_PORT:-80}"
SPREAD_COUNT="${SPREAD_COUNT:-4}"
WAIT_SECONDS="${WAIT_SECONDS:-120}"
INGRESS_PORTS="${INGRESS_PORTS:-80 443}"
AGENT_ADDR="${AGENT_ADDR:-127.0.0.1:9443}"
API_URL="${API_URL:-}"
# Helper containers the server recreates on its own.
IGNORE_CONTAINERS="${IGNORE_CONTAINERS:--preview-|_imghold_}"
[ -n "$API_URL" ] && export LEVELRAIL_API_URL="$API_URL"

AGENT_UNIT=levelrail-validate-agent
DROPIN="/etc/systemd/system/${SERVICE}.service.d/99-validate-engine-off.conf"
mkdir -p "$WORK_DIR"
chmod 700 "$WORK_DIR"
# A deleted app name stays held for undo, so each run gets its own probe name.
if [ -z "$PROBE_APP" ]; then
	[ -s "$WORK_DIR/probe-name" ] || echo "validate-probe-$(date +%s)" >"$WORK_DIR/probe-name"
	PROBE_APP="$(cat "$WORK_DIR/probe-name")"
fi

die() { echo "FAIL: $*" >&2; exit 1; }
pass() { echo "PASS: $*"; }

# field <python expression over d> reads JSON from stdin.
field() { python3 -c "import json,sys; d=json.load(sys.stdin); print($1)"; }

wait_for() {
	local what="$1" i=0
	shift
	until "$@" >/dev/null 2>&1; do
		i=$((i + 2))
		[ "$i" -lt "$WAIT_SECONDS" ] || die "timed out waiting for $what"
		sleep 2
	done
}

engine_state() { "$CLI" system engine --json | field 'd["engine"]'; }
engine_is() { [ "$(engine_state)" = "$1" ]; }
api_ready() { "$CLI" system engine --json; }
engine_pids() { pgrep -f "^${DATA_DIR}/core/engine" || true; }

app_node() { "$CLI" apps list --json | field "next((a.get('node_id') or 'local' for a in d if a['name']=='$1'), '')"; }
app_healthy() { "$CLI" apps list | awk -v n="$1" '$1==n && $2=="Healthy" {f=1} END {exit !f}'; }
app_exists() { "$CLI" apps list | awk -v n="$1" '$1==n {f=1} END {exit !f}'; }
node_id() { "$CLI" nodes list --json | field "next((n['id'] for n in (d if isinstance(d, list) else d.get('nodes') or []) if n.get('name')=='$1'), '')"; }

containers() { docker ps --no-trunc --format '{{.ID}}' | xargs -r docker inspect -f '{{.Name}} {{.Id}} {{.State.StartedAt}}' | grep -Ev -e "$IGNORE_CONTAINERS" | sort; }
placements() { "$CLI" apps list --json | field '"\n".join(a["name"]+" "+(a.get("node_id") or "local") for a in d)' | sort; }
per_node_apps() { "$CLI" api /api/v1/apps | field '" ".join(a["name"] for a in d if a.get("workload")=="per-node")'; }

cmd_backup() {
	local dir="${1:?backup needs a directory}"
	[ ! -e "$dir/data.tar.gz" ] || die "$dir already holds a backup"
	mkdir -p "$dir"
	chmod 700 "$dir"
	systemctl stop "$SERVICE"
	local rc=0
	tar -czf "$dir/data.tar.gz" -C "$(dirname "$DATA_DIR")" "$(basename "$DATA_DIR")" &&
		cp -a "$BIN_DIR/$SERVICE"* "$dir/" || rc=$?
	systemctl start "$SERVICE"
	[ "$rc" -eq 0 ] || die "backup failed"
	wait_for "the API" api_ready
	pass "backup in $dir"
}

cmd_snapshot() {
	containers >"$WORK_DIR/containers.before"
	placements >"$WORK_DIR/placement.before"
	pass "$(wc -l <"$WORK_DIR/containers.before") containers, $(wc -l <"$WORK_DIR/placement.before") apps recorded"
}

cmd_verify() {
	[ -f "$WORK_DIR/containers.before" ] || die "no snapshot, run snapshot first"
	containers >"$WORK_DIR/containers.after"
	placements >"$WORK_DIR/placement.after"
	local gone moved
	gone="$(comm -23 "$WORK_DIR/containers.before" "$WORK_DIR/containers.after")"
	moved="$(comm -23 "$WORK_DIR/placement.before" "$WORK_DIR/placement.after")"
	[ -z "$gone" ] || die "containers restarted or removed: $gone"
	[ -z "$moved" ] || die "apps moved or removed: $moved"
	pass "containers and placement unchanged"
}

cmd_engine_status() { "$CLI" system engine --json; }

cmd_ports() {
	local pid port held=""
	for pid in $(engine_pids); do
		for port in $INGRESS_PORTS; do
			if ss -ltnpH "sport = :$port" | grep -q "pid=$pid,"; then held="$held $port"; fi
		done
	done
	[ -z "$held" ] || die "engine process holds ingress ports:$held"
	pass "no engine process holds ports $INGRESS_PORTS (engine processes: $(engine_pids | wc -l))"
}

restart_service() {
	RESTARTED_AT="$(date +%s)"
	systemctl restart "$SERVICE"
	wait_for "the API" api_ready
}

journal() { journalctl -u "$SERVICE" --since "@$RESTARTED_AT" --no-pager -o cat; }

warned_in_journal() { journal | grep -qE 'needs? the decision engine'; }

cmd_restart() {
	restart_service
	wait_for "the engine" engine_is active
	cmd_ports
	journal | grep -E 'level=(WARN|ERROR)' || true
	if journal | grep -q 'decision engine stopped; restarting'; then echo "WARN: engine exit logged as a crash during restart"; fi
	pass "restart clean, engine active"
}

cmd_node_up() {
	[ -x "$AGENT_BIN" ] || die "agent binary missing at $AGENT_BIN"
	# The temporary node shares this Docker daemon, so each node would remove the other's replicas.
	local join per_node
	per_node="$(per_node_apps)" || die "cannot check for per-node apps"
	[ -z "$per_node" ] || die "per-node apps present, refusing node-up on a shared Docker daemon: $per_node"
	join="$("$CLI" nodes add --name "$NODE_NAME" --provider "$NODE_PROVIDER" --region "$NODE_REGION" \
		--zone "$NODE_ZONE" --control-plane "$AGENT_ADDR" --json)"
	mkdir -p "$WORK_DIR/agent"
	(
		umask 077
		printf 'APP_JOIN_TOKEN=%s\nAPP_CA_FINGERPRINT=%s\n' \
			"$(printf '%s' "$join" | field 'd["token"]')" "$(printf '%s' "$join" | field 'd.get("ca_fingerprint","")')" >"$WORK_DIR/agent.env"
	)
	systemd-run --unit="$AGENT_UNIT" --collect -p CPUQuota="$AGENT_CPU_QUOTA" -p EnvironmentFile="$WORK_DIR/agent.env" \
		-E APP_CONTROL_PLANE_ADDR="$AGENT_ADDR" -E APP_NODE_NAME="$NODE_NAME" -E APP_DATA_DIR="$WORK_DIR/agent" \
		-E APP_NODE_PROVIDER="$NODE_PROVIDER" -E APP_NODE_REGION="$NODE_REGION" -E APP_NODE_ZONE="$NODE_ZONE" \
		-E APP_AGENT_IDENTITY_FILE="$WORK_DIR/agent/identity.json" -E APP_AGENT_STORAGE_DIR="$WORK_DIR/agent/storage" \
		"$AGENT_BIN" >/dev/null
	wait_for "node $NODE_NAME" node_online
	pass "node $NODE_NAME joined"
}

node_online() {
	"$CLI" nodes list | awk -v n="$NODE_NAME" 'tolower($0) ~ n && tolower($0) ~ /online|ready|healthy/ {f=1} END {exit !f}'
}

cmd_node_down() {
	local id
	if ! id="$(node_id "$NODE_NAME" 2>/dev/null)"; then
		echo "SKIP: listing nodes needs a root token"
		return 0
	fi
	systemctl stop "$AGENT_UNIT" 2>/dev/null || true
	if [ -n "$id" ]; then
		"$CLI" nodes delete "$id" --yes
	fi
	rm -rf "$WORK_DIR/agent" "$WORK_DIR/agent.env"
	pass "node $NODE_NAME removed"
}

cmd_spread() {
	"$CLI" nodes zones
	"$CLI" nodes simulate --count "$SPREAD_COUNT"
}

probe_running() { docker ps --format '{{.Names}}' | grep -q "^${PROBE_APP}-"; }

cmd_probe() {
	! app_exists "$PROBE_APP" || die "$PROBE_APP already exists"
	"$CLI" apps create --name "$PROBE_APP" --image "$PROBE_IMAGE" --port "$PROBE_PORT" >/dev/null
	"$CLI" apps deploy "$PROBE_APP" --image "$PROBE_IMAGE" >/dev/null
	wait_for "$PROBE_APP to be healthy" app_healthy "$PROBE_APP"
	wait_for "a $PROBE_APP container" probe_running
	pass "$PROBE_APP deployed on $(app_node "$PROBE_APP")"
}

cmd_probe_clean() {
	if app_exists "$PROBE_APP"; then "$CLI" apps delete "$PROBE_APP" --yes >/dev/null; fi
	# A deleted name is held for undo, purge it so the next run can reuse it.
	"$CLI" apps purge "$PROBE_APP" --confirm "$PROBE_APP" >/dev/null 2>&1 || true
	pass "probe app $PROBE_APP removed"
}



# A preferred placement rule is something only the engine acts on, so it must be warned about.
set_preference() {
	printf '%s' '{"affinity":{"node_preferred":[{"weight":50,"term":{"key":"zone","op":"Exists"}}]}}' |
		"$CLI" api "/api/v1/apps/$PROBE_APP" -X PUT --input - >/dev/null
}

cmd_engine_off() {
	! app_exists "$PROBE_APP" || die "run probe-clean and remove $WORK_DIR/probe-name first"
	mkdir -p "$(dirname "$DROPIN")"
	printf '[Service]\nEnvironment=LEVELRAIL_CORE_MODE=off\n' >"$DROPIN"
	systemctl daemon-reload
	restart_service
	[ "$(engine_state)" = builtin ] || die "engine state is $(engine_state), want builtin"
	[ -z "$(engine_pids)" ] || die "engine process still running"
	cmd_probe
	set_preference
	"$CLI" system engine --json | field '"\n".join(d.get("warnings") or [])' | tee "$WORK_DIR/warnings"
	grep -qE 'needs? the decision engine' "$WORK_DIR/warnings" || die "status shows no engine warning"
	restart_service
	wait_for "the startup log warning" warned_in_journal
	pass "engine off: deploy works, status and startup log warn"
}

cmd_engine_on() {
	rm -f "$DROPIN"
	systemctl daemon-reload
	restart_service
	wait_for "the engine" engine_is active
	pass "engine active"
}

cmd_cleanup() {
	cmd_probe_clean
	cmd_node_down
	if [ -f "$DROPIN" ]; then cmd_engine_on; fi
}

cmd="${1:-}"
[ $# -gt 0 ] && shift
case "$cmd" in
backup | snapshot | verify | ports | restart | spread | probe | cleanup) "cmd_$cmd" "$@" ;;
engine-status | node-up | node-down | probe-clean | engine-off | engine-on) "cmd_${cmd//-/_}" "$@" ;;
*) die "unknown command '$cmd', see the header of this script" ;;
esac
