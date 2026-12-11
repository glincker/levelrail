#!/bin/sh
# Exercises install.sh's behind-NAT hint with a fake ip command. It extracts
# the functions, so nothing is installed and no container is needed.
#   scripts/test-install-nat.sh
set -eu

repo_root="$(cd "$(dirname "$0")/.." && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/bin"

for fn in local_ips behind_nat print_nat_hint; do
	awk -v f="$fn" '$0 ~ "^"f"\\(\\) \\{" {p=1} p {print} p && /^}/ {exit}' "$repo_root/install.sh" >>"$work/fns.sh"
done
grep -q '^print_nat_hint' "$work/fns.sh" || { echo "FAIL: functions not found in install.sh"; exit 1; }

# FAKE_ADDRS is a space list of local IPv4s, FAKE_SRC the default route source.
cat >"$work/bin/ip" <<'SH'
#!/bin/sh
case "$*" in
*"route get"*) [ -z "${FAKE_SRC:-}" ] || echo "1.1.1.1 via 10.0.0.1 dev eth0 src $FAKE_SRC uid 0" ;;
*) for a in ${FAKE_ADDRS:-}; do echo "2: eth0 inet $a/24 scope global eth0"; done ;;
esac
SH
chmod 755 "$work/bin/ip"

run() {
	# shellcheck disable=SC2016 # the snippet expands inside the child shell
	env -i PATH="$work/bin:/usr/bin:/bin" WORK="$work" REACH_STATE=blocked "$@" sh -c '
		set -eu
		HTTP_PORT=80; HTTPS_PORT=443; TUNNEL_DOCS_URL=https://example.test/tunnel
		log() { printf "%s\n" "$*"; }
		. "$WORK/fns.sh"
		print_nat_hint
		echo "exit-ok"
	' 2>&1
}

expect() {
	printf '%s' "$2" | grep -qF -- "$3" || { echo "FAIL $1: missing '$3' in:"; printf '%s\n' "$2"; exit 1; }
}
silent() {
	[ "$2" = "exit-ok" ] || { echo "FAIL $1: expected no hint, got:"; printf '%s\n' "$2"; exit 1; }
}

out="$(run PUBLIC_IP=203.0.113.9 FAKE_ADDRS=192.168.1.20)"
expect nat "$out" "behind NAT"
expect nat "$out" "on your router to 192.168.1.20 (ports 80 and 443)"
expect nat "$out" "https://example.test/tunnel"
expect nat-exit "$out" "exit-ok"

out="$(run PUBLIC_IP=203.0.113.9 "FAKE_ADDRS=10.8.0.2 192.168.1.20" FAKE_SRC=192.168.1.20)"
expect route-source "$out" "to 192.168.1.20 "

silent direct "$(run PUBLIC_IP=203.0.113.9 "FAKE_ADDRS=10.0.0.5 203.0.113.9")"
silent other-public "$(run PUBLIC_IP=203.0.113.9 FAKE_ADDRS=198.51.100.4)"
silent reachable "$(run PUBLIC_IP=203.0.113.9 FAKE_ADDRS=10.0.0.5 REACH_STATE=ok)"
silent no-public-ip "$(run PUBLIC_IP= FAKE_ADDRS=192.168.1.20)"
silent ipv6-public "$(run PUBLIC_IP=2001:db8::1 FAKE_ADDRS=192.168.1.20)"
silent no-local-ips "$(run PUBLIC_IP=203.0.113.9)"

echo "PASS: install.sh NAT hint"
