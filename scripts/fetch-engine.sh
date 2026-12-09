#!/usr/bin/env bash
# Optional decision engine fetch for image and release builds, from the public npm registry.
# Does nothing (exit 0) when release/engine-version.txt is empty or missing.
#
# usage: fetch-engine.sh [--dry-run] --os <linux|darwin> --arch <amd64|arm64> --dest <dir> [--plain-names] [--from-dir <dir>]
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

case "$os" in linux | darwin) ;; *) echo "fetch-engine: --os must be linux or darwin" >&2; exit 2 ;; esac
case "$arch" in amd64 | arm64) ;; *) echo "fetch-engine: --arch must be amd64 or arm64" >&2; exit 2 ;; esac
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
pkg="@levelrail/core-${os}-${npm_arch}"

# Staged names stay fixed because the server looks for "levelrail-core" beside itself.
# Without --plain-names the files carry the platform so several can share one folder.
out_bin="levelrail-core"
if [ "$plain" != 1 ]; then
  out_bin="levelrail-core_${os}_${arch}"
fi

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
  tarball="${from_dir}/levelrail-core-${os}-${npm_arch}-${version}.tgz"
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

# The tarball may hold only the binary, its signature, LICENSE and package.json.
bad="$(tar -tzf "$tarball" | grep -vxE 'package/(bin/levelrail-core|bin/levelrail-core\.sig|LICENSE|package\.json)' | grep -vxE 'package/bin/?|package/' || true)"
[ -z "$bad" ] || { echo "fetch-engine: unexpected files in ${pkg}@${version}" >&2; exit 1; }
for f in bin/levelrail-core bin/levelrail-core.sig; do
  tar -tzf "$tarball" | grep -qx "package/$f" || { echo "fetch-engine: missing ${f} in ${pkg}@${version}" >&2; exit 1; }
done

mkdir -p "$tmp/x"
tar -xzf "$tarball" -C "$tmp/x" package/bin/levelrail-core package/bin/levelrail-core.sig
[ -s "$tmp/x/package/bin/levelrail-core" ] && [ -s "$tmp/x/package/bin/levelrail-core.sig" ] ||
  { echo "fetch-engine: empty file in ${pkg}@${version}" >&2; exit 1; }

mkdir -p "$dest"
install -m 0755 "$tmp/x/package/bin/levelrail-core" "$dest/$out_bin"
install -m 0644 "$tmp/x/package/bin/levelrail-core.sig" "$dest/${out_bin}.sig"
echo "optional decision engine ${version} staged for ${os}/${arch}"
