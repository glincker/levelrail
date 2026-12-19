#!/usr/bin/env bash
# Runs the freeze lane guard set in one command so a pre-push never surprises.
# Usage: scripts/release-guards.sh [--list]
# Env: LEVELRAIL_GO_LOCK=<dir> serialises each go test through a mkdir lock (unset = no lock),
#      LEVELRAIL_GUARDS_ONLY=<substring of a check name> runs only matching checks.
set -uo pipefail

cd "$(git rev-parse --show-toplevel)"

# name|package|test pattern (all run without -short, the budget test skips under it)
GO_CHECKS=(
	"spec-reserved-names|./internal/spec|^TestReservedNames"
	"authz-matrix|./internal/api|AuthzMatrix"
	"routes|./internal/api|^TestRoute"
	"openapi|./internal/api|OpenAPI"
	"secret-fields|./internal/api|^TestAPIStructsDoNotSerializeSecretLookingFields$"
	"mutating-routes-audited|./internal/api|^TestRESTMutatingRoutesAreAudited$"
	"org-isolation|./internal/api|^TestOrgIsolation"
	"body-ref-guard|./internal/api|^(TestBodyResourceRefsAreAuthorized|TestBodyRefGuardFlagsNewDecodeAppUpdateCaller)$"
	"decode-json-guard|./internal/api|^TestDecodeJSONGuardNoNewRawIdiom$"
	"dashboard-budget|./internal/api|^TestDashboardEndpointBudget$"
)
SCRIPT_CHECKS=(
	"fanin|scripts/check-fanin.sh"
	"migration-versions|scripts/check-migration-versions.sh"
)

if [ "${1:-}" = "--list" ]; then
	for c in "${GO_CHECKS[@]}"; do IFS='|' read -r n p t <<<"$c"; echo "$n: go test -count=1 -run '$t' $p"; done
	for c in "${SCRIPT_CHECKS[@]}"; do IFS='|' read -r n s <<<"$c"; echo "$n: $s"; done
	exit 0
fi

only="${LEVELRAIL_GUARDS_ONLY:-}"
lock="${LEVELRAIL_GO_LOCK:-}"
fail=0

wanted() { [ -z "$only" ] || [[ "$1" == *"$only"* ]]; }

run_go() { # <pkg> <pattern>
	local rc
	if [ -n "$lock" ]; then until mkdir "$lock" 2>/dev/null; do sleep 20; done; fi
	go test -count=1 -run "$2" "$1" >"$out" 2>&1
	rc=$?
	if [ -n "$lock" ]; then rmdir "$lock" 2>/dev/null; fi
	return $rc
}

out="$(mktemp)"
trap 'rm -f "$out"' EXIT

report() { # <name> <rc>
	if [ "$2" -eq 0 ]; then echo "PASS $1"; else echo "FAIL $1"; tail -n 20 "$out"; fail=1; fi
}

for c in "${GO_CHECKS[@]}"; do
	IFS='|' read -r n p t <<<"$c"
	wanted "$n" || continue
	run_go "$p" "$t"
	report "$n" $?
done
for c in "${SCRIPT_CHECKS[@]}"; do
	IFS='|' read -r n s <<<"$c"
	wanted "$n" || continue
	if [ ! -x "$s" ]; then echo "SKIP $n (missing)"; continue; fi
	"$s" >"$out" 2>&1
	report "$n" $?
done

exit "$fail"
