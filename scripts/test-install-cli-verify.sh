#!/bin/sh
# Host-side check that install-cli.sh always verifies the download and that the
# only bypass is the long UNSAFE override. Uses a local http mirror, no docker.
set -eu

root="$(cd "$(dirname "$0")/.." && pwd)"
t="$(mktemp -d)"
srv=""
cleanup() { [ -z "$srv" ] || kill "$srv" 2>/dev/null || true; rm -rf "$t"; }
trap cleanup EXIT

os="$(uname -s | tr '[:upper:]' '[:lower:]')"
arch="$(uname -m)"
case "$arch" in x86_64) arch=amd64 ;; aarch64) arch=arm64 ;; esac
asset="levelrail-cli-${os}-${arch}"

for d in good tampered nosums; do
	mkdir -p "$t/rel/$d"
	printf '#!/bin/sh\nexit 0\n' >"$t/rel/$d/$asset"
done
(cd "$t/rel/good" && { sha256sum "$asset" 2>/dev/null || shasum -a 256 "$asset"; } >checksums.txt)
printf '%064d  %s\n' 0 "$asset" >"$t/rel/tampered/checksums.txt"

port="$(python3 -I -c 'import socket;s=socket.socket();s.bind(("127.0.0.1",0));print(s.getsockname()[1])')"
python3 -I -m http.server "$port" --bind 127.0.0.1 --directory "$t/rel" >/dev/null 2>&1 &
srv=$!
i=0
until curl -fs "http://127.0.0.1:${port}/good/checksums.txt" >/dev/null 2>&1; do
	i=$((i + 1))
	[ "$i" -lt 50 ] || { echo "mirror did not start"; exit 1; }
	sleep 0.2
done

run() {
	d="$1"
	shift
	rm -rf "$t/prefix"
	env -u APP_INSTALL_VERIFY LEVELRAIL_VERSION=v0.1.0 LEVELRAIL_INSECURE_MIRROR=1 \
		LEVELRAIL_RELEASE_BASE_URL="http://127.0.0.1:${port}/${d}" PREFIX="$t/prefix" \
		"$@" sh "$root/install-cli.sh" --no-man --no-completions 2>&1 || true
}
fail() { echo "FAIL: $1"; echo "$2"; exit 1; }

out="$(run good)"
echo "$out" | grep -q "Checksum verified" || fail "good download not verified" "$out"

out="$(run tampered)"
echo "$out" | grep -q "checksum mismatch" || fail "tampered download accepted" "$out"
[ ! -e "$t/prefix/bin/levelrail-cli" ] || fail "tampered binary was installed" "$out"

out="$(run nosums)"
echo "$out" | grep -q "refusing to install an unverified binary" || fail "missing checksums.txt accepted" "$out"
echo "$out" | grep -q "UNSAFE_INSTALL" && fail "error message advertises the bypass" "$out"

out="$(run nosums LEVELRAIL_SKIP_CHECKSUM=1)"
echo "$out" | grep -q "refusing to install" || fail "old SKIP_CHECKSUM name still bypasses" "$out"

out="$(run nosums LEVELRAIL_UNSAFE_INSTALL_WITHOUT_CHECKSUM=1)"
echo "$out" | grep -q "UNSAFE:" || fail "override did not warn loudly" "$out"
[ -x "$t/prefix/bin/levelrail-cli" ] || fail "override did not install" "$out"

mkdir -p "$t/fakecosign" "$t/rel/tagged/v0.1.0"
printf '#!/bin/sh\nexit 0\n' >"$t/fakecosign/cosign"
chmod 755 "$t/fakecosign/cosign"
cp "$t/rel/good/$asset" "$t/rel/good/checksums.txt" "$t/rel/tagged/v0.1.0/"
out="$(run tagged)"
echo "$out" | grep -q "Checksum verified" || fail "<base>/<tag>/<asset> mirror layout not read" "$out"

if ! command -v cosign >/dev/null 2>&1; then
	out="$(run good LEVELRAIL_VERSION=v9.9.9)"
	echo "$out" | grep -q "signature was NOT verified" || fail "cosign-less mirror install must warn" "$out"
	[ -x "$t/prefix/bin/levelrail-cli" ] || fail "cosign-less mirror install must still work" "$out"
fi

out="$(run good LEVELRAIL_VERSION=v9.9.9 PATH="$t/fakecosign:$PATH")"
echo "$out" | grep -q "should publish checksums.txt.sigstore.json" || fail "signed-era release without a bundle accepted" "$out"
[ ! -e "$t/prefix/bin/levelrail-cli" ] || fail "unsigned binary was installed" "$out"

out="$(run good LEVELRAIL_VERSION=v9.9.9 APP_INSTALL_VERIFY=off)"
[ -x "$t/prefix/bin/levelrail-cli" ] || fail "APP_INSTALL_VERIFY=off did not install" "$out"

echo "install-cli verify checks passed"
