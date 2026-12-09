#!/usr/bin/env bash
# Optional decision engine fetch for image and release builds.
# Does nothing (exit 0) unless a pinned version and a fetch token and source are all set.
#
# usage: fetch-engine.sh [--dry-run] --os <linux|darwin> --arch <amd64|arm64> --dest <dir> [--plain-names]
# env:   LEVELRAIL_CORE_FETCH_TOKEN  read-only token (never printed)
#        LEVELRAIL_CORE_FETCH_REPO   owner/name of the source releases
#        LEVELRAIL_CORE_VERSION_FILE override for release/engine-version.txt
set -euo pipefail

dry=0 os="" arch="" dest="" plain=0
while [ $# -gt 0 ]; do
  case "$1" in
    --dry-run) dry=1 ;;
    --plain-names) plain=1 ;;
    --os) os="${2:-}"; shift ;;
    --arch) arch="${2:-}"; shift ;;
    --dest) dest="${2:-}"; shift ;;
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

asset="levelrail-core_${os}_${arch}"
if [ "$plain" = 1 ]; then
  out_bin="levelrail-core"
else
  out_bin="$asset"
fi

if [ "$dry" = 1 ]; then
  echo "platform: ${os}/${arch}"
  echo "asset: ${asset}"
  echo "target: ${dest}/${out_bin}"
  echo "target: ${dest}/${out_bin}.sig"
  exit 0
fi

if [ -z "$version" ] || [ -z "${LEVELRAIL_CORE_FETCH_TOKEN:-}" ] || [ -z "${LEVELRAIL_CORE_FETCH_REPO:-}" ]; then
  echo "optional decision engine: not configured, skipping"
  exit 0
fi

command -v gh >/dev/null 2>&1 || { echo "fetch-engine: gh CLI is required" >&2; exit 1; }
export GH_TOKEN="$LEVELRAIL_CORE_FETCH_TOKEN"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

fetched=0
for tag in "$version" "v${version}"; do
  if gh release download "$tag" --repo "$LEVELRAIL_CORE_FETCH_REPO" --dir "$tmp" \
    --pattern "$asset" --pattern "${asset}.sig" --pattern "levelrail-core_checksums.txt" >/dev/null 2>&1; then
    fetched=1
    break
  fi
done
[ "$fetched" = 1 ] || { echo "fetch-engine: download failed for version ${version} (${os}/${arch})" >&2; exit 1; }

for f in "$asset" "${asset}.sig" levelrail-core_checksums.txt; do
  [ -s "$tmp/$f" ] || { echo "fetch-engine: missing ${f}" >&2; exit 1; }
done

want="$(awk -v a="$asset" '$2 == a || $2 == "*" a { print $1 }' "$tmp/levelrail-core_checksums.txt" | head -n1)"
[ -n "$want" ] || { echo "fetch-engine: no checksum entry for ${asset}" >&2; exit 1; }
if command -v sha256sum >/dev/null 2>&1; then
  got="$(sha256sum "$tmp/$asset" | awk '{print $1}')"
else
  got="$(shasum -a 256 "$tmp/$asset" | awk '{print $1}')"
fi
[ "$want" = "$got" ] || { echo "fetch-engine: checksum mismatch for ${asset}" >&2; exit 1; }

mkdir -p "$dest"
install -m 0755 "$tmp/$asset" "$dest/$out_bin"
install -m 0644 "$tmp/${asset}.sig" "$dest/${out_bin}.sig"
echo "optional decision engine ${version} staged for ${os}/${arch}"
