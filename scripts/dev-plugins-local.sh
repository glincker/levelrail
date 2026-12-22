#!/usr/bin/env bash
# Developer machines only: build the first-party provider plugins from this checkout, sign them
# with a throwaway key and reinstall them into the local control plane so they run from local
# images (the pinned registry digests are not pullable here). Output stays outside the repo.
#
#   LOCAL_DATA_DIR=$HOME/levelrail-local scripts/dev-plugins-local.sh [name...]
#
# Env: LOCAL_DATA_DIR (as dev-local.sh), LOCAL_API_PORT (8080), PLUGINS_KEY (optional key file).
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
dir="${LOCAL_DATA_DIR:-$HOME/levelrail-local}"
api="http://127.0.0.1:${LOCAL_API_PORT:-8080}"
export BUILDX_BUILDER="${BUILDX_BUILDER:-desktop-linux}"
export PLUGINS_OUT="${PLUGINS_OUT:-$dir/plugins-dev}"
jar="$(mktemp)"
trap 'rm -f "$jar"' EXIT

[ -f "$dir/dev-login-token" ] || { echo "dev-plugins-local: start scripts/dev-local.sh first" >&2; exit 1; }
names=("$@")
[ "${#names[@]}" -gt 0 ] || names=(scaleway alibaba tencent)

"$root/scripts/plugins-build.sh" all "${names[@]}"

# The token is read from a 0600 file and sent as a query value only to loopback.
curl -sS -c "$jar" -o /dev/null "$api/api/v1/auth/dev-login?token=$(cat "$dir/dev-login-token")&next=/"

call() { curl -sS -b "$jar" -H 'Content-Type: application/json' -w ' [%{http_code}]' "$@"; }
pub="$(cat "$PLUGINS_OUT/publisher.pub")"
kid="$(cat "$PLUGINS_OUT/publisher.key-id")"
body="$(python3 -c 'import json,sys;print(json.dumps({"name":"local-dev","public_key":sys.argv[1]}))' "$pub")"
echo "key: $(call -X POST -d "$body" "$api/api/v1/plugin-keys" | tail -c 40)"

for n in "${names[@]}"; do
	call -X DELETE "$api/api/v1/plugins/$n" >/dev/null || true
	body="$(python3 -c '
import json,sys
d=sys.argv[1]
print(json.dumps({"manifest":open(d+"/plugin.yaml").read(),"signature":open(d+"/plugin.sig").read().strip(),"key_id":sys.argv[2],"approve_abilities":["read"]}))' "$PLUGINS_OUT/$n" "$kid")"
	echo "$n install: $(call -X POST -d "$body" "$api/api/v1/plugins" | tail -c 120)"
	echo "$n enable: $(call -X POST -d '{}' "$api/api/v1/plugins/$n/enable" | tail -c 40)"
done
