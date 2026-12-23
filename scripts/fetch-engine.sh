#!/usr/bin/env bash
# Optional decision engine fetch for image and release builds, from the public npm registry.
# Does nothing (exit 0) when release/engine-version.txt is empty or missing.
#
# usage: fetch-engine.sh [--dry-run] --os <linux|darwin|windows> --arch <amd64|arm64> --dest <dir> [--plain-names] [--from-dir <dir>]
#   --from-dir  use already packed tarballs from <dir> instead of running npm pack
# env:   LEVELRAIL_CORE_VERSION_FILE override for release/engine-version.txt
set -euo pipefail

dry=0 os="" arch="" dest="" plain=0 from_dir=""
while [ $# -gt 0 ]; do
  case "$1" in
    --dry-run) dry=1 ;;
    --plain-names) plain=1 ;;
    --os) os="${2:-}"; shift ;;
    --arch) arch="${2:-}"; shift ;;
    --dest) dest="${2:-}"; shift ;;
    --from-dir) from_dir="${2:-}"; shift ;;
    *) echo "fetch-engine: unknown argument $1" >&2; exit 2 ;;
  esac
  shift
done

case "$os" in
  linux | darwin) ;;
  windows | win32) os="windows" ;;
  *) echo "fetch-engine: --os must be linux, darwin or windows" >&2; exit 2 ;;
esac
case "$arch" in amd64 | arm64) ;; *) echo "fetch-engine: --arch must be amd64 or arm64" >&2; exit 2 ;; esac
if [ "$os" = "windows" ] && [ "$arch" != "amd64" ]; then
  echo "fetch-engine: windows is amd64 only" >&2
  exit 2
fi
[ -n "$dest" ] || { echo "fetch-engine: --dest is required" >&2; exit 2; }

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
version_file="${LEVELRAIL_CORE_VERSION_FILE:-$root/release/engine-version.txt}"
version=""
if [ -f "$version_file" ]; then
  version="$(tr -d '[:space:]' < "$version_file")"
fi

# npm names x64 where Go names amd64.
npm_arch="$arch"
[ "$arch" = "amd64" ] && npm_arch="x64"
npm_os="$os" ext=""
if [ "$os" = "windows" ]; then
  npm_os="win32" ext=".exe"
fi
pkg="@levelrail/core-${npm_os}-${npm_arch}"

# Staged names stay fixed because the server looks for "levelrail-core" beside itself.
# Without --plain-names the files carry the platform so several can share one folder.
out_bin="levelrail-core${ext}"
if [ "$plain" != 1 ]; then
  out_bin="levelrail-core_${os}_${arch}${ext}"
fi
src="bin/levelrail-core${ext}"

if [ "$dry" = 1 ]; then
  echo "platform: ${os}/${arch}"
  echo "package: ${pkg}@${version:-unset}"
  echo "target: ${dest}/${out_bin}"
  echo "target: ${dest}/${out_bin}.sig"
  exit 0
fi

if [ -z "$version" ]; then
  echo "optional decision engine: not configured, skipping"
  exit 0
fi

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

tarball=""
if [ -n "$from_dir" ]; then
  tarball="${from_dir}/levelrail-core-${npm_os}-${npm_arch}-${version}.tgz"
  [ -f "$tarball" ] || tarball=""
  [ -n "$tarball" ] || { echo "fetch-engine: no packed ${pkg}@${version} in ${from_dir}" >&2; exit 1; }
else
  command -v npm >/dev/null 2>&1 || { echo "fetch-engine: npm is required" >&2; exit 1; }
  mkdir -p "$tmp/pack"
  (cd "$tmp/pack" && npm pack "${pkg}@${version}" --silent >/dev/null) ||
    { echo "fetch-engine: npm pack failed for ${pkg}@${version}" >&2; exit 1; }
  tarball="$(find "$tmp/pack" -name '*.tgz' | head -n1)"
  [ -n "$tarball" ] || { echo "fetch-engine: npm pack produced no tarball for ${pkg}@${version}" >&2; exit 1; }
fi

# The tarball may hold only the binary, its signature, LICENSE, README.md and package.json.
# List once: piping tar into grep -q fails under pipefail when grep exits early.
list="$(tar -tzf "$tarball")" || { echo "fetch-engine: cannot read ${pkg}@${version}" >&2; exit 1; }
bad="$(grep -vxE "package/(${src//./\\.}|${src//./\\.}\\.sig|LICENSE|README\\.md|package\\.json)" <<<"$list" | grep -vxE 'package/bin/?|package/' || true)"
[ -z "$bad" ] || { echo "fetch-engine: unexpected files in ${pkg}@${version}" >&2; exit 1; }
for f in "$src" "$src.sig"; do
  grep -qx "package/$f" <<<"$list" || { echo "fetch-engine: missing ${f} in ${pkg}@${version}" >&2; exit 1; }
done

mkdir -p "$tmp/x"
tar -xzf "$tarball" -C "$tmp/x" "package/$src" "package/$src.sig"
[ -s "$tmp/x/package/$src" ] && [ -s "$tmp/x/package/$src.sig" ] ||
  { echo "fetch-engine: empty file in ${pkg}@${version}" >&2; exit 1; }

mkdir -p "$dest"
install -m 0755 "$tmp/x/package/$src" "$dest/$out_bin"
install -m 0644 "$tmp/x/package/$src.sig" "$dest/${out_bin}.sig"
echo "optional decision engine ${version} staged for ${os}/${arch}"
