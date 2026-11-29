#!/usr/bin/env bash
# Local packaging check: builds the CLI for this host, installs it with install-cli.sh
# into a scratch PREFIX (never the real home or /usr/local), and checks the symlink,
# completions, man pages and uninstall. Builds deb, rpm and apk when nfpm is installed.
# Set PACKAGING_SIZE=1 to also compare a plain build with a -trimpath -s -w build.
# Usage: scripts/packaging-test.sh
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
work="$(mktemp -d "${TMPDIR:-/tmp}/lr-packaging.XXXXXX")"
trap 'rm -rf "$work"' EXIT
fail() { echo "FAIL: $*" >&2; exit 1; }
ok() { echo "ok: $*"; }

echo "== build"
(cd "$root" && go build -trimpath -ldflags "-s -w" -o "$work/levelrail-cli" ./cmd/levelrail-cli)
"$work/levelrail-cli" version >/dev/null || fail "built binary does not run"

if [ "${PACKAGING_SIZE:-}" = "1" ]; then
	(cd "$root" && go build -o "$work/plain" ./cmd/levelrail-cli)
	plain="$(wc -c <"$work/plain")"
	slim="$(wc -c <"$work/levelrail-cli")"
	echo "size: plain ${plain} bytes, stripped ${slim} bytes, saved $(((plain - slim) * 100 / plain)) percent"
	[ "$("$work/plain" version | head -1)" = "$("$work/levelrail-cli" version | head -1)" ] || fail "version output differs"
	rm -f "$work/plain"
fi

echo "== install into a scratch prefix"
prefix="$work/prefix"
export HOME="$work/home"
mkdir -p "$HOME"
for run in 1 2; do
	LEVELRAIL_BINARY_FILE="$work/levelrail-cli" PREFIX="$prefix" sh "$root/install-cli.sh" >"$work/install$run.log" 2>&1 ||
		{ cat "$work/install$run.log" >&2; fail "install run $run"; }
done
ok "install and re-run (upgrade)"

[ -x "$prefix/bin/levelrail-cli" ] || fail "binary missing"
[ -L "$prefix/bin/lrail" ] || fail "lrail is not a symlink"
[ "$(readlink "$prefix/bin/lrail")" = "levelrail-cli" ] || fail "lrail points at the wrong target"
"$prefix/bin/lrail" version >/dev/null || fail "lrail does not run"
ok "binary and lrail symlink"

for f in bash-completion/completions/levelrail-cli bash-completion/completions/lrail \
	zsh/site-functions/_levelrail-cli zsh/site-functions/_lrail \
	fish/vendor_completions.d/levelrail-cli.fish fish/vendor_completions.d/lrail.fish; do
	[ -s "$prefix/share/$f" ] || fail "completion missing: $f"
done
grep -q "lrail" "$prefix/share/bash-completion/completions/lrail" || fail "lrail bash completion does not name lrail"
bash -n "$prefix/share/bash-completion/completions/lrail" || fail "bash completion syntax"
ok "completions for both names"

for f in lrail.1 levelrail-cli.1 levelrail-cli-apps.1; do
	[ -s "$prefix/share/man/man1/$f" ] || fail "man page missing: $f"
done
if command -v man >/dev/null 2>&1; then
	MANPATH="$prefix/share/man" man -w lrail >/dev/null 2>&1 || fail "man cannot find lrail"
fi
ok "man pages"

# Nothing may land in the scratch HOME when PREFIX is set.
[ -z "$(find "$HOME" -type f 2>/dev/null | head -1)" ] || fail "install wrote into HOME: $(find "$HOME" -type f | head -3)"
ok "nothing outside the prefix"

echo "== no completions flag"
p2="$work/p2"
LEVELRAIL_BINARY_FILE="$work/levelrail-cli" PREFIX="$p2" sh "$root/install-cli.sh" --no-completions >/dev/null 2>&1
[ ! -e "$p2/share/bash-completion" ] || fail "--no-completions still wrote completions"
[ -s "$p2/share/man/man1/lrail.1" ] || fail "man pages missing with --no-completions"
ok "--no-completions"

echo "== uninstall"
PREFIX="$prefix" sh "$root/install-cli.sh" --uninstall >/dev/null
[ -z "$(find "$prefix" -type f -o -type l | head -1)" ] || fail "files left after uninstall: $(find "$prefix" -type f -o -type l | head -3)"
ok "uninstall leaves nothing"

if command -v nfpm >/dev/null 2>&1; then
	echo "== nfpm packages"
	os="$(uname -s | tr '[:upper:]' '[:lower:]')"
	arch="$(uname -m)"
	case "$arch" in x86_64) arch=amd64 ;; aarch64) arch=arm64 ;; esac
	mkdir -p "$work/bin"
	cp "$work/levelrail-cli" "$work/bin/levelrail-cli-linux-amd64"
	cp "$work/levelrail-cli" "$work/bin/levelrail-cli-linux-arm64"
	[ "$os" = linux ] || echo "note: host is $os, the packaged binary is a host build used only to list contents"
	GEN_BINARY="$work/levelrail-cli" "$root/scripts/release/build-cli-packages.sh" v0.0.0-test "$work/bin" "$work/pkgs" >/dev/null
	for f in "$work"/pkgs/levelrail-cli-linux-amd64.*; do
		echo "-- $(basename "$f")"
		case "$f" in
		*.deb) command -v dpkg >/dev/null 2>&1 && dpkg -c "$f" | head -20 ;;
		*.rpm) command -v rpm >/dev/null 2>&1 && rpm -qlp "$f" | head -20 ;;
		*.apk) tar -tzf "$f" 2>/dev/null | head -20 ;;
		esac || true
	done
	ok "nfpm built deb, rpm and apk ($arch)"
else
	echo "skip: nfpm not installed (go install github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.47.0)"
fi

echo "ALL OK"
