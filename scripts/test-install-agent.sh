#!/bin/sh
# Dry-run checks for install-agent.sh: nothing is installed, no root needed.
set -eu

here="$(cd "$(dirname "$0")" && pwd)"
script="$here/install-agent.sh"
unit="$here/../deploy/packaging/systemd/levelrail-agent-standalone.service"
fail=0

check() {
	if ! printf '%s' "$2" | grep -q -- "$3"; then
		printf 'FAIL %s: missing %s\n' "$1" "$3" >&2
		fail=1
	fi
}

out="$(printf 'tok_abc123' | sh "$script" --dry-run --server https://cp.example.com --ca-fingerprint ab12 --token-stdin --name w2 2>&1)"
check install "$out" 'write /etc/levelrail-agent/agent.env (mode 0600)'
check install "$out" 'systemctl restart levelrail-agent'
check install "$out" 'cp.example.com'
check install "$out" 'checksum'
if printf '%s' "$out" | grep -q 'tok_abc123'; then
	printf 'FAIL the token leaked into dry-run output\n' >&2
	fail=1
fi

mesh="$(printf 'tok_abc123' | sh "$script" --dry-run --server cp.example.com:9443 --token-stdin --mesh 2>&1)"
check mesh "$mesh" 'AmbientCapabilities=CAP_NET_ADMIN'
check mesh "$mesh" 'DeviceAllow=/dev/net/tun rw'

un="$(sh "$script" --dry-run --uninstall 2>&1)"
check uninstall "$un" 'Docker data and other software stay untouched'
if printf '%s' "$un" | grep -q 'docker rm\|docker volume'; then
	printf 'FAIL uninstall touches docker\n' >&2
	fail=1
fi

if sh "$script" --dry-run --token-stdin </dev/null >/dev/null 2>&1; then
	printf 'FAIL a missing --server must fail\n' >&2
	fail=1
fi

if [ "$(sh "$script" --print-unit)" != "$(cat "$unit")" ]; then
	printf 'FAIL the packaged unit drifted from the one the script writes\n' >&2
	fail=1
fi

if ! sh "$script" --print-unit --unit-name levelrail-agent-b | grep -q '^StateDirectory=levelrail-agent-b$'; then
	printf 'FAIL --unit-name must change the unit state directory\n' >&2
	fail=1
fi

check reach "$out" 'check that cp.example.com:9443 accepts a TCP connection'

state="$(mktemp -d)"
: >"$state/identity.json"
kept="$(printf 'tok_abc123' | LEVELRAIL_AGENT_STATE_DIR="$state" sh "$script" --dry-run --server cp.example.com --token-stdin 2>&1)"
check kept "$kept" 'will NOT be used'
check kept "$kept" 'reenroll'
again="$(printf 'tok_abc123' | LEVELRAIL_AGENT_STATE_DIR="$state" sh "$script" --dry-run --server cp.example.com --ca-fingerprint ab12 --token-stdin --reenroll 2>&1)"
check reenroll "$again" 'identity.json.old-'
[ -f "$state/identity.json" ] || {
	printf 'FAIL dry-run moved the identity\n' >&2
	fail=1
}
rm -rf "$state"

# Runs the real install path with root-only steps and systemctl stubbed.
work="$(mktemp -d)"
mkdir -p "$work/bin"
cat >"$work/bin/systemctl" <<'STUB'
#!/bin/sh
case "$1" in
restart)
	printf 'restart\n' >>"$STUB_DIR/calls"
	if [ "$STUB_MODE" = restart-fails ] && [ ! -f "$STUB_DIR/failed" ]; then
		: >"$STUB_DIR/failed"
		exit 1
	fi
	: >"$STUB_DIR/active"
	[ "$STUB_MODE" != enrolls ] || printf 'new' >"$LEVELRAIL_AGENT_STATE_DIR/identity.json"
	;;
stop) rm -f "$STUB_DIR/active" ;;
is-active) [ -f "$STUB_DIR/active" ] ;;
esac
STUB
chmod +x "$work/bin/systemctl"
awk '/^if \[ "\$UNINSTALL" -eq 1 \]; then$/ {
	print "preflight_host() { :; }"
	print "detect_arch() { GOARCH=amd64; }"
	print "check_reachable() { :; }"
	print "ensure_docker() { :; }"
} { print }' "$script" >"$work/install.sh"
: >"$work/agent-bin"

# seed lays out an enrolled node joined to old.example.
seed() {
	rm -rf "$work/n"
	mkdir -p "$work/n/state" "$work/n/conf"
	printf 'old' >"$work/n/state/identity.json"
	printf 'oldprev' >"$work/n/state/identity.json.prev"
	printf 'APP_CONTROL_PLANE_ADDR=old.example:9443\nAPP_NODE_NAME=w1\n' >"$work/n/conf/agent.env"
	cp "$work/n/conf/agent.env" "$work/env.orig"
}

# node MODE ARGS... runs the installer against the seeded node.
node() {
	mode="$1"
	shift
	printf 'tok_abc123' | PATH="$work/bin:$PATH" STUB_DIR="$work/n" STUB_MODE="$mode" \
		LEVELRAIL_AGENT_STATE_DIR="$work/n/state" LEVELRAIL_AGENT_CONF_DIR="$work/n/conf" \
		LEVELRAIL_AGENT_UNIT="$work/n/unit" LEVELRAIL_AGENT_BIN="$work/n/agent" \
		LEVELRAIL_BINARY_FILE="$work/agent-bin" sh "$work/install.sh" --wait 0 --token-stdin "$@" 2>&1
}

unchanged() {
	if [ "$(cat "$work/n/state/identity.json")" != old ] || [ "$(cat "$work/n/state/identity.json.prev")" != oldprev ] ||
		! cmp -s "$work/env.orig" "$work/n/conf/agent.env" ||
		[ -n "$(find "$work/n" -name '*.old-*')" ]; then
		printf 'FAIL %s: identity or agent.env not as before\n' "$1" >&2
		fail=1
	fi
}

refused() {
	if [ "$2" -eq 0 ]; then
		printf 'FAIL %s must exit non-zero\n' "$1" >&2
		fail=1
	fi
}

# --wait 0 never sees an enrollment; restart-fails aborts through set -e.
for mode in never restart-fails; do
	seed
	rc=0
	got="$(node "$mode" --server new.example --ca-fingerprint ab12 --reenroll)" || rc=$?
	refused "reenroll $mode" "$rc"
	unchanged "reenroll $mode"
	check "reenroll $mode" "$got" 'delete the old node first, or pass a new --name'
	check "reenroll $mode" "$got" 'agent.env were restored'
	if [ "$(grep -c restart "$work/n/calls")" -ne 2 ]; then
		printf 'FAIL reenroll %s: the old agent was not restarted\n' "$mode" >&2
		fail=1
	fi
	if printf '%s' "$got" | grep -q 'tok_abc123'; then
		printf 'FAIL the token leaked on reenroll failure\n' >&2
		fail=1
	fi
done

seed
if ! node enrolls --wait 4 --server new.example --ca-fingerprint ab12 --reenroll >/dev/null ||
	[ "$(cat "$work/n/state/identity.json")" != new ] ||
	! grep -q '^APP_CONTROL_PLANE_ADDR=new.example:9443$' "$work/n/conf/agent.env" ||
	[ -n "$(find "$work/n/conf" -name '*.old-*')" ]; then
	printf 'FAIL a successful reenroll must keep the new identity and env\n' >&2
	fail=1
fi

seed
rc=0
got="$(node never --server new.example --reenroll)" || rc=$?
refused 'unpinned reenroll' "$rc"
unchanged 'unpinned reenroll'
check 'unpinned reenroll' "$got" 'needs --ca-fingerprint'
[ ! -f "$work/n/calls" ] && [ ! -f "$work/n/agent" ] || {
	printf 'FAIL unpinned reenroll changed the node\n' >&2
	fail=1
}

seed
rc=0
got="$(node never --server new.example)" || rc=$?
refused 'upgrade to another server' "$rc"
unchanged 'upgrade to another server'
check 'upgrade to another server' "$got" 're-run with --reenroll'
[ ! -f "$work/n/calls" ] && [ ! -f "$work/n/agent" ] || {
	printf 'FAIL upgrade to another server changed the node\n' >&2
	fail=1
}

seed
same="$(node never --dry-run --server https://old.example)" || {
	printf 'FAIL an upgrade against the same server must pass\n' >&2
	fail=1
}
if printf '%s' "$same" | grep -q 'no --ca-fingerprint'; then
	printf 'FAIL an upgrade must not warn about the fingerprint\n' >&2
	fail=1
fi
check 'unpinned first install' "$mesh" 'APP_ALLOW_UNPINNED_ENROLL=1'

seed
printf 'APP_CA_FINGERPRINT=ab12\nAPP_MESH_ENABLED=true\nAPP_CUSTOM=a=b c\nAPP_JOIN_TOKEN=stale\n' >>"$work/n/conf/agent.env"
if ! LEVELRAIL_OPEN_NODE_PORTS=0 node never --wait 4 --server old.example >/dev/null; then
	printf 'FAIL upgrade without flags must succeed\n' >&2
	fail=1
fi
envfile="$(cat "$work/n/conf/agent.env")"
for line in APP_CONTROL_PLANE_ADDR=old.example:9443 APP_NODE_NAME=w1 APP_CA_FINGERPRINT=ab12 APP_MESH_ENABLED=1 'APP_CUSTOM=a=b c'; do
	check 'upgrade keeps env' "$envfile" "^${line}\$"
done
check 'upgrade keeps mesh unit' "$(cat "$work/n/unit")" 'AmbientCapabilities=CAP_NET_ADMIN'
if printf '%s' "$envfile" | grep -q 'APP_JOIN_TOKEN' || [ "$(grep -c APP_MESH_ENABLED "$work/n/conf/agent.env")" -ne 1 ]; then
	printf 'FAIL upgrade kept a join token or duplicated a key\n' >&2
	fail=1
fi
case "$(ls -l "$work/n/conf/agent.env")" in
-rw-------*) ;;
*)
	printf 'FAIL agent.env must stay mode 0600\n' >&2
	fail=1
	;;
esac

# A failed move, or a signal right after a completed one, must both restore.
real_mv="$(command -v mv)"
for how in fails killed; do
	seed
	cat >"$work/bin/mv" <<STUB
#!/bin/sh
case "\$2" in
*identity.json.old-*[0-9])
	case "\$1" in
	*identity.json)
		[ $how != fails ] || exit 1
		"$real_mv" "\$@"
		kill -TERM "\$PPID"
		exit 0
		;;
	esac
	;;
esac
exec "$real_mv" "\$@"
STUB
	chmod +x "$work/bin/mv"
	rc=0
	got="$(node never --server new.example --ca-fingerprint ab12 --reenroll)" || rc=$?
	rm -f "$work/bin/mv"
	refused "aside move $how" "$rc"
	unchanged "aside move $how"
	check "aside move $how" "$got" 'agent.env were restored'
done
rm -rf "$work"

# Only resolve, connect and timeout exit codes may abort; 35 is a TLS failure.
# shellcheck disable=SC2034,SC2329
for code in 0 35 52 56 6 7 28; do
	got=0
	(
		eval "$(sed -n '/^check_reachable()/,/^}/p' "$script")"
		curl() { return "$code"; }
		fatal() { exit 1; }
		warn() { :; }
		DRY=0 KEEP_IDENTITY=0 SERVER=cp:9443
		check_reachable
	) || got=1
	want=0
	case "$code" in 6 | 7 | 28) want=1 ;; esac
	if [ "$got" -ne "$want" ]; then
		printf 'FAIL reachability with curl exit %s\n' "$code" >&2
		fail=1
	fi
done

# The newest listed release can be a kit/ or desktop/ tag.
# shellcheck disable=SC2034,SC2329
picked="$(
	eval "$(sed -n '/^resolve_version()/,/^}/p' "$script")"
	curl() { printf '%s\n' '"tag_name": "desktop/v9.0.0",' '"tag_name": "kit/v1.2.3",' '"tag_name": "v1.2.3",' '"tag_name": "v1.2.2",'; }
	fatal() { exit 1; }
	VERSION="" LEVELRAIL_RELEASE_BASE_URL="" HTTPS_ONLY="=https" REPO=o/r
	resolve_version
	printf '%s' "$VERSION"
)"
if [ "$picked" != "v1.2.3" ]; then
	printf 'FAIL version lookup picked %s\n' "$picked" >&2
	fail=1
fi

[ "$fail" -eq 0 ] && echo "install-agent tests passed"
exit "$fail"
