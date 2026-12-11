#!/usr/bin/env bash
# Checks the admission secret exception stays narrow.
set -euo pipefail
cd "$(dirname "$0")/.."
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
fail=0

report() { # file, then target and rule pairs
	local out="$1"
	shift
	jq -n '{Results: [$ARGS.positional | range(0; length; 2) as $i | {Target: .[$i], Secrets: [{RuleID: .[$i + 1]}]}]}' --args "$@" >"$tmp/$out"
}
check() { # want, image ref, report
	local got
	got="$(bash scripts/template-secret-count.sh "$2" "$tmp/$3")"
	[ "$got" = "$1" ] || { echo "FAIL $2 $3: want $1, got $got"; fail=1; }
}

report hit.json /app/dist/index.mjs private-key
report path.json /app/dist/other.mjs private-key
report rule.json /app/dist/index.mjs github-pat
report twice.json /app/dist/index.mjs private-key /app/dist/index.mjs private-key
report mixed.json /app/dist/index.mjs private-key /app/.npmrc npm-access-token
report snake.json /etc/ssl/private/ssl-cert-snakeoil.key private-key
report snake-more.json /etc/ssl/private/ssl-cert-snakeoil.key private-key /app/server.key private-key
echo '{}' >"$tmp/none.json"

check 0 voidauth/voidauth:1.19.1 hit.json
check 0 docker.io/voidauth/voidauth:1.19.1 hit.json
check 1 voidauth/voidauth:1.19.1 path.json
check 1 voidauth/voidauth:1.19.1 rule.json
check 1 voidauth/voidauth:1.19.1 twice.json
check 1 voidauth/voidauth:1.19.1 mixed.json
check 1 ghcr.io/voidauth/voidauth:1.19.1 hit.json
check 1 voidauth/voidauth-extra:1.19.1 hit.json
check 1 postgres:17.12-alpine hit.json
check 0 portabase/portabase:1.37.1 snake.json
check 1 portabase/portabase:1.37.1 snake-more.json
check 1 postgres:17.12-alpine snake.json
check 0 voidauth/voidauth:1.19.1 none.json
[ "$fail" = 0 ] && echo "ok template-secret-count"
exit "$fail"
