#!/bin/sh
# Checks the installers' firewall block against fake ufw and firewall-cmd, on a plain shell.
set -eu

here="$(cd "$(dirname "$0")" && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
fail=0

block() { sed -n '/^# firewall:begin$/,/^# firewall:end$/p' "$1"; }
block "$here/../install.sh" >"$tmp/block.sh"
if [ ! -s "$tmp/block.sh" ] || [ "$(block "$here/install-agent.sh")" != "$(cat "$tmp/block.sh")" ]; then
	echo "FAIL the firewall block differs between the installers" >&2
	exit 1
fi

cat >"$tmp/fakes.sh" <<'FAKES'
log() { printf '%s\n' "$*"; }
warn() { printf 'warning: %s\n' "$*"; }
FAKES
mkdir "$tmp/bin"
cat >"$tmp/bin/ufw" <<'FAKE'
#!/bin/sh
case "$*" in
status) echo "Status: $UFW_STATE" ;;
"show added") cat "$RULES" ;;
"delete allow "*) grep -vx "ufw allow $3" "$RULES" >"$RULES.new" || true; mv "$RULES.new" "$RULES" ;;
"allow "*) echo "ufw allow $2" >>"$RULES" ;;
esac
FAKE
# A script, not a function: sh function names cannot contain a hyphen.
cat >"$tmp/bin/firewall-cmd" <<'FAKE'
#!/bin/sh
[ "$FWD_STATE" = running ] || exit 1
case "$*" in
--state) ;;
*--query-port=*) grep -qx "${*##*=}" "$RULES" ;;
"--permanent --add-port="*) echo "${2#*=}" >>"$RULES" ;;
"--permanent --remove-port="*) grep -vx "${2#*=}" "$RULES" >"$RULES.new" || true; mv "$RULES.new" "$RULES" ;;
esac
FAKE
chmod +x "$tmp/bin/ufw" "$tmp/bin/firewall-cmd"

# run UFW_STATE FWD_STATE COMMAND: ufw and firewalld never touch the real host.
run() {
	PATH="$tmp/bin:$PATH" UFW_STATE="$1" FWD_STATE="$2" RULES="$tmp/rules" REC="$tmp/state/record" \
		sh -c "set -eu; . '$tmp/fakes.sh'; . '$tmp/block.sh'; $3" 2>&1
}
expect() {
	if ! printf '%s' "$2" | grep -qF -- "$3"; then
		printf 'FAIL %s: missing %s\n%s\n' "$1" "$3" "$2" >&2
		fail=1
	fi
}
rules() { tr '\n' ';' <"$tmp/rules"; }
equals() {
	if [ "$2" != "$3" ]; then
		printf 'FAIL %s: got %s, want %s\n' "$1" "$2" "$3" >&2
		fail=1
	fi
}
# shellcheck disable=SC2016 # expanded by the inner shell.
open='open_ports "$REC" 9443/tcp 51820/udp'
# shellcheck disable=SC2016
close='close_ports "$REC"'

echo "ufw allow 9443/tcp comment 'mine'" >"$tmp/rules"
out="$(run active off "$open")"
expect ufw "$out" "9443/tcp is already allowed in ufw"
expect ufw "$out" "Opened 51820/udp in ufw."
expect ufw "$out" "security lists"
run active off "$open" >/dev/null
equals "ufw rerun" "$(cat "$tmp/state/record")" "ufw 51820/udp"
run active off "$close" >/dev/null
equals "ufw uninstall keeps the operator rule" "$(rules)" "ufw allow 9443/tcp comment 'mine';"

: >"$tmp/rules"
out="$(run inactive running "$open")"
expect firewalld "$out" "Opened 9443/tcp in firewalld."
equals "firewalld rules" "$(rules)" "9443/tcp;51820/udp;"
run inactive running "$close" >/dev/null
equals "firewalld uninstall" "$(rules)" ""

out="$(run inactive off "$open")"
expect inactive "$out" "No active ufw or firewalld"
equals "inactive changes nothing" "$(rules)" ""

out="$(LEVELRAIL_OPEN_NODE_PORTS=0 run active running "$open")"
expect optout "$out" "host firewall left alone"
equals "opt-out changes nothing" "$(rules)" ""

# The control plane port follows APP_AGENT_ADDR, and loopback opens no TCP port.
specs() {
	APP_AGENT_ADDR="$1" sh -c "set -eu; $(sed -n '/^agent_port() {/,/^}/p;/^node_port_specs() {/,/^}/p;/^valid_port() {/,/^}/p;/^unit_env() {/,/^}/p' "$here/../install.sh")
UNIT_PATH='$tmp/unit' DROPIN_DIR='$tmp/dropins'
node_port_specs"
}
equals "default port" "$(specs '')" "9443/tcp 51820/udp"
equals "env override" "$(specs ':7443')" "7443/tcp 51820/udp"
equals "loopback" "$(specs '127.0.0.1:9443')" "51820/udp"
mkdir -p "$tmp/dropins"
printf '[Service]\nEnvironment=APP_AGENT_ADDR=0.0.0.0:7000\n' >"$tmp/dropins/50-own.conf"
equals "drop-in override" "$(specs '')" "7000/tcp 51820/udp"

[ "$fail" -eq 0 ] && echo "install firewall tests passed"
exit "$fail"
