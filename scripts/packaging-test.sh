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

echo "== installer hardening (stub CLI, scratch dirs only)"
hard_failed=0
hard_fail() { echo "FAIL: $*" >&2; hard_failed=1; }
hard_ok() { echo "ok: $*"; }
# shellcheck disable=SC2012
perm() { ls -ld "$1" | cut -c1-10; }
stub="$work/stub-cli"
cat >"$stub" <<'EOF'
#!/bin/sh
case "${1:-}" in
version) echo "stub 0.0.0" ;;
completion) echo "# completion ${2:-} for $(basename "$0")" ;;
docs)
	out=""
	while [ $# -gt 0 ]; do
		[ "$1" != "--out-dir" ] || out="$2"
		shift
	done
	(umask 077; printf '.TH X 1\n' >"$out/levelrail-cli-apps.1")
	;;
esac
EOF
chmod 0755 "$stub"
inst() { LEVELRAIL_BINARY_FILE="$stub" PREFIX="$1" sh "$root/install-cli.sh" "${@:2}"; }

# 1. A tampered install record must not delete files outside the install dirs.
t="$work/h1"
mkdir -p "$t"
: >"$t/victim1"
: >"$t/victim2"
: >"$t/victim3"
inst "$t/prefix" >/dev/null 2>&1 || hard_fail "h1 baseline install"
printf '%s\n' "$t/prefix/bin/../../victim1" "$t/prefix/bin/./../../victim3" "victim2" >>"$t/prefix/share/levelrail-cli/installed-files"
(cd "$t" && inst "$t/prefix" >/dev/null 2>&1) || true
(cd "$t" && inst "$t/prefix" --uninstall >/dev/null 2>&1) || true
for v in victim1 victim2 victim3; do
	[ -f "$t/$v" ] || hard_fail "record entry deleted a file outside the install dirs ($v)"
done
[ -f "$t/victim1" ] && [ -f "$t/victim2" ] && [ -f "$t/victim3" ] && hard_ok "tampered record ignored"

# 2. Installer writes must not follow pre-planted symlinks.
t="$work/h2"
mkdir -p "$t/prefix/share/bash-completion/completions" "$t/prefix/share/man/man1"
echo ORIG >"$t/tgt1"
echo ORIG >"$t/tgt2"
ln -s "$t/tgt1" "$t/prefix/share/bash-completion/completions/levelrail-cli.tmp"
ln -s "$t/tgt2" "$t/prefix/share/man/man1/lrail.1"
inst "$t/prefix" >/dev/null 2>&1 || true
[ "$(cat "$t/tgt1")" = ORIG ] || hard_fail "completion temp file wrote through a symlink"
[ "$(cat "$t/tgt2")" = ORIG ] || hard_fail "man page copy wrote through a symlink"
[ "$(cat "$t/tgt1")" = ORIG ] && [ "$(cat "$t/tgt2")" = ORIG ] && hard_ok "no write through symlinks"

# 3. Explicit modes under a strict umask, no leftover temp files.
t="$work/h3"
mkdir -p "$t"
cp "$stub" "$t/src"
chmod 0600 "$t/src"
(umask 077; LEVELRAIL_BINARY_FILE="$t/src" PREFIX="$t/prefix" sh "$root/install-cli.sh") >/dev/null 2>&1 || hard_fail "h3 install"
[ "$(perm "$t/prefix/bin/levelrail-cli")" = "-rwxr-xr-x" ] || hard_fail "binary mode is $(perm "$t/prefix/bin/levelrail-cli"), want -rwxr-xr-x"
[ "$(perm "$t/prefix/share/man/man1/lrail.1")" = "-rw-r--r--" ] || hard_fail "man page mode is $(perm "$t/prefix/share/man/man1/lrail.1"), want -rw-r--r--"
[ "$(perm "$t/prefix/share/man/man1/levelrail-cli-apps.1")" = "-rw-r--r--" ] || hard_fail "generated man page mode is $(perm "$t/prefix/share/man/man1/levelrail-cli-apps.1")"
[ "$(perm "$t/prefix/share/bash-completion/completions/lrail")" = "-rw-r--r--" ] || hard_fail "completion mode is $(perm "$t/prefix/share/bash-completion/completions/lrail")"
[ -z "$(find "$t/prefix" \( -name '*.tmp' -o -name '.levelrail-cli.new.*' \) | head -1)" ] || hard_fail "temp files left behind"
[ "$(perm "$t/prefix/bin/levelrail-cli")" = "-rwxr-xr-x" ] && [ "$(perm "$t/prefix/share/man/man1/lrail.1")" = "-rw-r--r--" ] && hard_ok "explicit modes"

# 3b. A completion failure after the binary landed keeps the binary and the record.
t="$work/h3b"
mkdir -p "$t/prefix/share"
: >"$t/prefix/share/bash-completion"
rc=0
inst "$t/prefix" >/dev/null 2>"$t/err" || rc=$?
[ "$rc" -eq 0 ] || hard_fail "completion mkdir failure aborted the install (exit $rc)"
[ -x "$t/prefix/bin/levelrail-cli" ] || hard_fail "binary missing after a completion failure"
grep -q 'levelrail-cli$' "$t/prefix/share/levelrail-cli/installed-files" 2>/dev/null || hard_fail "install record lost after a completion failure"
[ -s "$t/prefix/share/man/man1/lrail.1" ] || hard_fail "man pages skipped because completions failed"
[ "$rc" -eq 0 ] && [ -s "$t/prefix/share/levelrail-cli/installed-files" ] && hard_ok "partial failure keeps binary and record"

# 3c. Upgrade removes only entries missing from the new record.
t="$work/h3c"
inst "$t/prefix" >/dev/null 2>&1 || hard_fail "h3c install"
: >"$t/prefix/share/man/man1/stale.1"
printf '%s\n' "$t/prefix/share/man/man1/stale.1" >>"$t/prefix/share/levelrail-cli/installed-files"
inst "$t/prefix" >/dev/null 2>&1 || hard_fail "h3c upgrade"
[ ! -e "$t/prefix/share/man/man1/stale.1" ] || hard_fail "stale record entry survived an upgrade"
{ [ -s "$t/prefix/share/man/man1/lrail.1" ] && [ -x "$t/prefix/bin/levelrail-cli" ]; } || hard_fail "upgrade lost current files"

# 3c. The stage file name is unique and a planted predictable name is never followed.
t="$work/h3c"
mkdir -p "$t/prefix/bin"
cp "$stub" "$t/src"
echo KEEP >"$t/victim"
ln -s "$t/victim" "$t/prefix/bin/.levelrail-cli.new.$$"
LEVELRAIL_BINARY_FILE="$t/src" PREFIX="$t/prefix" sh "$root/install-cli.sh" >/dev/null 2>&1 || hard_fail "h3c install"
[ "$(cat "$t/victim")" = KEEP ] || hard_fail "stage file wrote through a planted symlink"
hard_ok "unpredictable stage name"

# 3d. As root, a group or world writable install dir is refused (skipped for other users).
if [ "$(id -u)" -eq 0 ]; then
	t="$work/h3d"
	mkdir -p "$t/prefix/bin"
	chmod 0777 "$t/prefix/bin"
	cp "$stub" "$t/src"
	if LEVELRAIL_BINARY_FILE="$t/src" PREFIX="$t/prefix" sh "$root/install-cli.sh" >/dev/null 2>&1; then
		hard_fail "root install into a world writable dir was allowed"
	fi
	hard_ok "root refuses a writable install dir"
fi

# 4. A foreign lrail symlink is never replaced, executed or deleted.
t="$work/h4"
mkdir -p "$t/prefix/bin"
printf '#!/bin/sh\ntouch "%s/ran"\n' "$t" >"$t/foreign"
chmod 0755 "$t/foreign"
ln -s "$t/foreign" "$t/prefix/bin/lrail"
inst "$t/prefix" >/dev/null 2>&1 || true
[ "$(readlink "$t/prefix/bin/lrail")" = "$t/foreign" ] || hard_fail "installer replaced a foreign lrail symlink"
[ ! -e "$t/ran" ] || hard_fail "installer executed a foreign lrail"
rm -f "$t/prefix/share/levelrail-cli/installed-files"
inst "$t/prefix" --uninstall >/dev/null 2>&1 || true
[ -L "$t/prefix/bin/lrail" ] || hard_fail "no-record uninstall deleted a foreign lrail symlink"
[ "$(readlink "$t/prefix/bin/lrail" 2>/dev/null)" = "$t/foreign" ] && [ ! -e "$t/ran" ] && hard_ok "foreign lrail left alone"

# 5. A custom install dir without PREFIX does not create a sibling share dir.
t="$work/h5"
mkdir -p "$t"
LEVELRAIL_BINARY_FILE="$stub" LEVELRAIL_CLI_INSTALL_DIR="$t/custom/bin" sh "$root/install-cli.sh" >"$t/out" 2>&1 || hard_fail "h5 install"
[ -x "$t/custom/bin/levelrail-cli" ] || hard_fail "custom dir binary missing"
[ ! -e "$t/custom/share" ] || hard_fail "custom install dir created a sibling share dir"
LEVELRAIL_CLI_INSTALL_DIR="$t/custom/bin" sh "$root/install-cli.sh" --uninstall >/dev/null 2>&1 || true
[ -z "$(find "$t/custom" -type f -o -type l | head -1)" ] || hard_fail "custom dir uninstall left files: $(find "$t/custom" -type f -o -type l | head -3)"
[ ! -e "$t/custom/share" ] && hard_ok "custom install dir stays self-contained"

# 6. HOME unset still works, and relative paths are refused.
t="$work/h6"
mkdir -p "$t"
for run in 1 2; do
	env -u HOME LEVELRAIL_BINARY_FILE="$stub" PREFIX="$t/prefix" sh "$root/install-cli.sh" >"$t/out$run" 2>&1 || hard_fail "install with HOME unset failed on run $run"
done
rc=0
(cd "$t" && LEVELRAIL_BINARY_FILE="$stub" PREFIX="relprefix" sh "$root/install-cli.sh" >"$t/rel.out" 2>&1) || rc=$?
{ [ "$rc" -ne 0 ] && grep -qi 'absolute' "$t/rel.out" && [ ! -e "$t/relprefix" ]; } || hard_fail "relative PREFIX was accepted"
rc=0
(cd "$t" && LEVELRAIL_BINARY_FILE="$stub" LEVELRAIL_CLI_INSTALL_DIR="relbin" sh "$root/install-cli.sh" >"$t/rel2.out" 2>&1) || rc=$?
{ [ "$rc" -ne 0 ] && grep -qi 'absolute' "$t/rel2.out" && [ ! -e "$t/relbin" ]; } || hard_fail "relative install dir was accepted"

# 7. Signature policy with a stub curl and cosign (no network).
t="$work/h7"
mkdir -p "$t/stubs" "$t/mirror"
cat >"$t/stubs/curl" <<'EOF'
#!/bin/sh
out=""
url=""
while [ $# -gt 0 ]; do
	case "$1" in
	-o) out="$2"; shift ;;
	--proto | --connect-timeout | --max-time | -H) shift ;;
	-*) ;;
	*) url="$1" ;;
	esac
	shift
done
f="$MIRROR_DIR/$(basename "$url")"
[ -f "$f" ] || exit 22
if [ -n "$out" ]; then cp "$f" "$out"; else cat "$f"; fi
EOF
cat >"$t/stubs/cosign" <<'EOF'
#!/bin/sh
printf '%s\n' "$@" >>"$COSIGN_LOG"
exit 0
EOF
chmod 0755 "$t/stubs/curl" "$t/stubs/cosign"
h_os="$(uname -s | tr '[:upper:]' '[:lower:]')"
h_arch="$(uname -m)"
case "$h_arch" in x86_64) h_arch=amd64 ;; aarch64) h_arch=arm64 ;; esac
h_asset="levelrail-cli-${h_os}-${h_arch}"
cp "$stub" "$t/mirror/$h_asset"
(cd "$t/mirror" && { sha256sum "$h_asset" 2>/dev/null || shasum -a 256 "$h_asset"; } >checksums.txt)
sig_install() {
	v="$1"
	shift
	env PATH="$t/stubs:$PATH" MIRROR_DIR="$t/mirror" COSIGN_LOG="$t/cosign.log" LEVELRAIL_RELEASE_BASE_URL="https://mirror.invalid" \
		LEVELRAIL_VERSION="$v" PREFIX="$t/prefix-$v" "$@" sh "$root/install-cli.sh" --no-man --no-completions
}
rc=0
sig_install v1.5.0 >"$t/a.out" 2>&1 || rc=$?
[ "$rc" -ne 0 ] || hard_fail "signed-era release without a bundle installed while cosign is present (should fail closed)"
sig_install v1.5.0 LEVELRAIL_UNSAFE_INSTALL_WITHOUT_SIGNATURE=1 >"$t/b.out" 2>&1 || hard_fail "LEVELRAIL_UNSAFE_INSTALL_WITHOUT_SIGNATURE=1 did not allow the unsigned install"
sig_install v1.5.1 APP_INSTALL_VERIFY=off >"$t/b2.out" 2>&1 || hard_fail "APP_INSTALL_VERIFY=off did not allow the unsigned install"
sig_install v0.1.0 >"$t/c.out" 2>&1 || hard_fail "old release without a bundle should still install"
: >"$t/mirror/checksums.txt.sigstore.json"
: >"$t/cosign.log"
sig_install v1.6.0 >"$t/d.out" 2>&1 || hard_fail "bundle present install failed: $(cat "$t/d.out")"
# UNSAFE_INSTALL_WITHOUT_SIGNATURE only covers a bundle that cannot be fetched, never one that downloads.
: >"$t/cosign.log"
sig_install v1.6.1 LEVELRAIL_UNSAFE_INSTALL_WITHOUT_SIGNATURE=1 >"$t/d2.out" 2>&1 || hard_fail "bundle present with LEVELRAIL_UNSAFE_INSTALL_WITHOUT_SIGNATURE=1 failed: $(cat "$t/d2.out")"
[ -s "$t/cosign.log" ] || hard_fail "LEVELRAIL_UNSAFE_INSTALL_WITHOUT_SIGNATURE=1 skipped cosign although the bundle downloaded"
grep -q '^\^https://.*release\\.yml@refs/(tags/v\.\*|heads/main)\$$' "$t/cosign.log" || hard_fail "cosign identity regexp is not anchored and pinned to the release workflow: $(grep 'github.com' "$t/cosign.log" | head -1)"

# 8. Packaging templates and release scripts.
t="$work/h8"
mkdir -p "$t"
for a in darwin-arm64 darwin-amd64 linux-arm64 linux-amd64; do printf '%s  levelrail-cli-%s\n' "$(printf '%064d' 1)" "$a"; done >"$t/sums"
for a in windows-amd64.exe windows-arm64.exe; do printf '%s  levelrail-cli-%s\n' "$(printf '%064d' 2)" "$a"; done >>"$t/sums"
if "$root/scripts/render-homebrew-formula.sh" v1.2.3 "$t/sums" levelrail-core >"$t/core.rb" 2>"$t/core.err"; then
	hard_fail "render-homebrew-formula.sh emitted a formula with an unfilled placeholder"
fi
"$root/scripts/render-homebrew-formula.sh" v1.2.3 "$t/sums" levelrail-core --allow-placeholder >"$t/core2.rb" 2>/dev/null || hard_fail "--allow-placeholder was not accepted"
for tm in levelrail levelrail-cli; do
	"$root/scripts/render-homebrew-formula.sh" v1.2.3 "$t/sums" "$tm" >"$t/$tm.rb" 2>/dev/null || hard_fail "render $tm"
	grep -q 'generate_completions_from_executable(bin/"levelrail-cli", "completion", base_name: "levelrail-cli")' "$t/$tm.rb" || hard_fail "$tm formula completions lack base_name levelrail-cli"
done
grep -q 'conflicts_with "levelrail-cli"' "$t/levelrail.rb" || hard_fail "levelrail formula has no conflicts_with levelrail-cli"
"$root/scripts/release/gen-windows-manifests.sh" v1.2.3 "$t/sums" "$t/win" >/dev/null 2>&1 || hard_fail "gen-windows-manifests"
if grep -Eq '^[[:space:]]+- lrail$' "$t"/win/winget/manifests/g/Glincker/LevelrailCli/*/*.installer.yaml; then
	hard_fail "winget manifest claims a second command that it cannot create"
fi
GEN_BINARY="" "$root/scripts/release/build-cli-packages.sh" v1.2.3 "$t/emptybin" "$t/out" >/dev/null 2>"$t/pk.err" || true
grep -q 'GEN_BINARY' "$t/pk.err" || hard_fail "build-cli-packages.sh error does not mention GEN_BINARY"

[ "$hard_failed" -eq 0 ] || fail "installer hardening checks failed (see FAIL lines above)"
ok "installer hardening and packaging checks"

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
