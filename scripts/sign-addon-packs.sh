#!/usr/bin/env bash
# Signs every *.pack.json in a directory when a key file path is provided, else leaves them unsigned.
# Signing must run in a protected environment job. The key must never reach a job that runs build code
# from a release tag, or that code can sign anything. CI signing is an owner decision and is not wired up.
set -euo pipefail

dir="${1:?usage: sign-addon-packs.sh <packs dir>}"
key_file="${ADDON_SIGNING_KEY_FILE:-}"
key_id="${ADDON_PUBLISHER_KEY_ID:-}"

if [ -n "$key_file" ] && [ -z "$key_id" ]; then
  echo "ADDON_SIGNING_KEY_FILE is set but ADDON_PUBLISHER_KEY_ID is not" >&2
  exit 1
fi
if [ -z "$key_file" ] && [ -n "$key_id" ]; then
  echo "ADDON_PUBLISHER_KEY_ID is set but ADDON_SIGNING_KEY_FILE is not" >&2
  exit 1
fi
if [ -z "$key_file" ]; then
  echo "addon packs left unsigned: no signing key file provided, sign them manually (levelrail-cli addons pack sign)"
  exit 0
fi

for pack in "$dir"/*.pack.json; do
  go run ./cmd/levelrail-cli addons pack sign \
    --key-file "$key_file" --publisher-key-id "$key_id" "$pack"
  base="$(basename "$pack")"
  # The published hash must describe the signed bytes.
  (cd "$dir" && sha256sum "$base" > "${base%.pack.json}.pack.sha256")
done
