#!/bin/sh
# Host-side check of install.sh's download source order with a fake curl: a
# network failure moves to the next source, a checksum mismatch never does.
# Runs only the extracted fetch functions, so it needs no root, docker or systemd.
set -eu

root="$(cd "$(dirname "$0")/.." && pwd)"
t="$(mktemp -d)"
trap 'rm -rf "$t"' EXIT
mkdir -p "$t/bin" "$t/second"

# Pull the functions under test out of install.sh by name.
for fn in mirror_release_base fetch_binary fetch_from_source npm_source_dir; do
	awk -v n="$fn" '$0 == n "() {" { p = 1 } p { print } p && $0 == "}" { exit }' "$root/install.sh"
done >"$t/funcs.sh"

printf '#!/bin/sh\nexit 0\n' >"$t/second/levelrail-linux-amd64"
good="$(sha256sum "$t/second/levelrail-linux-amd64" 2>/dev/null | awk '{print $1}' || true)"
[ -n "$good" ] || good="$(shasum -a 256 "$t/second/levelrail-linux-amd64" | awk '{print $1}')"

# Fake curl: the first host always fails like a blocked network; the second serves $t/second.
cat >"$t/bin/curl" <<'SH'
#!/bin/sh
out=""
url=""
while [ $# -gt 0 ]; do
	case "$1" in
	-o) out="$2"; shift ;;
	https://*) url="$1" ;;
	esac
	shift
done
case "$url" in
https://blocked.example/*) exit 7 ;;
https://second.example/*) cp "$SECOND_DIR/${url##*/}" "$out" ;;
*) exit 7 ;;
esac
SH
chmod 755 "$t/bin/curl"

run() {
	printf '%s  levelrail-linux-amd64\n' "$1" >"$t/second/checksums.txt"
	# shellcheck disable=SC2016 # the inner script expands in the child shell
	env PATH="$t/bin:$PATH" SECOND_DIR="$t/second" ROOT="$t" sh -c '
		log() { printf "%s\n" "$*"; }
		warn() { printf "warning: %s\n" "$*" >&2; }
		fatal() { printf "fatal: %s\n" "$*" >&2; exit 1; }
		signature_pinned() { return 1; }
		verify_signature() { return 0; }
		checksum_unavailable() { fatal "$1"; }
		ensure_cosign() { :; }
		resolve_version() { VERSION=v1.0.0; }
		. "$ROOT/funcs.sh"
		HTTPS_ONLY="=https"; GOARCH=amd64; VERSION=v1.0.0; REPO=x/y; BIN_PATH="$ROOT/none"
		BUNDLE_FILE=""; NO_COSIGN=1; VERIFY_MODE=off; SAME_BINARY=0
		LEVELRAIL_RELEASE_BASE_URL=https://blocked.example/rel
		LEVELRAIL_SOURCE_FALLBACK=1
		LEVELRAIL_FALLBACK_RELEASE_BASE_URL=https://second.example
		export LEVELRAIL_RELEASE_BASE_URL LEVELRAIL_SOURCE_FALLBACK LEVELRAIL_FALLBACK_RELEASE_BASE_URL
		fetch_binary "$ROOT/out.bin"
	' 2>&1
}

zero="0000000000000000000000000000000000000000000000000000000000000000"
if out="$(run "$zero")"; then
	echo "FAIL: mismatched checksum was accepted"; echo "$out"; exit 1
fi
echo "$out" | grep -q "checksum mismatch" || { echo "FAIL: no mismatch error"; echo "$out"; exit 1; }

out="$(run "$good")" || { echo "FAIL: clean second source rejected"; echo "$out"; exit 1; }
echo "$out" | grep -q "source: https://second.example" || { echo "FAIL: source not printed"; echo "$out"; exit 1; }
echo "install source fallback ok"
