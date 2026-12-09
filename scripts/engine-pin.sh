#!/usr/bin/env bash
# Bumps release/engine-version.txt when a newer decision engine is published and its signature verifies.
#
# usage: engine-pin.sh [--dry-run]
# env:   ENGINE_PIN_PACKAGE (default @levelrail/core), ENGINE_PIN_LATEST (skip the npm lookup),
#        ENGINE_PIN_VERSION_FILE, ENGINE_PIN_KEY
set -euo pipefail

dry=0
case "${1:-}" in
  --dry-run) dry=1 ;;
  "") ;;
  *) echo "engine-pin: unknown argument $1" >&2; exit 2 ;;
esac

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
pkg="${ENGINE_PIN_PACKAGE:-@levelrail/core}"
version_file="${ENGINE_PIN_VERSION_FILE:-$root/release/engine-version.txt}"
key="${ENGINE_PIN_KEY:-$root/internal/core/engine_key.txt}"

current=""
[ -f "$version_file" ] && current="$(tr -d '[:space:]' < "$version_file")"
if [ -z "$current" ]; then
  echo "engine-pin: no decision engine is pinned, nothing to do"
  exit 0
fi

latest="${ENGINE_PIN_LATEST:-}"
[ -n "$latest" ] || latest="$(npm view "$pkg" version)"
# Only plain releases are pinned, never prereleases.
[[ "$latest" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "engine-pin: unusable version '$latest'" >&2; exit 1; }

newest="$(printf '%s\n%s\n' "$current" "$latest" | sort -V | tail -n1)"
if [ "$latest" = "$current" ] || [ "$newest" != "$latest" ]; then
  echo "engine-pin: pinned ${current} is up to date (latest ${latest})"
  exit 0
fi

if [ "$dry" = 1 ]; then
  echo "engine-pin: would bump ${current} to ${latest}"
  exit 0
fi

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
echo "$latest" > "$tmp/version"
LEVELRAIL_CORE_VERSION_FILE="$tmp/version" "$root/scripts/fetch-engine.sh" \
  --os linux --arch amd64 --dest "$tmp/engine" --plain-names

# Same check the server makes: ECDSA over SHA-256, signature as base64 or raw DER.
sig="$tmp/engine/levelrail-core.sig"
if base64 -d < "$sig" > "$tmp/sig.der" 2>/dev/null && [ -s "$tmp/sig.der" ]; then
  sig="$tmp/sig.der"
fi
openssl dgst -sha256 -verify "$key" -signature "$sig" "$tmp/engine/levelrail-core" >/dev/null ||
  { echo "engine-pin: signature of ${latest} does not verify" >&2; exit 1; }

echo "$latest" > "$version_file"
echo "engine-pin: bumped ${current} to ${latest}"
if [ -n "${GITHUB_OUTPUT:-}" ]; then
  echo "version=${latest}" >> "$GITHUB_OUTPUT"
fi
