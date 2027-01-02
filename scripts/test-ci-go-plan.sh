#!/usr/bin/env bash
# Table tests for scripts/ci-go-plan.sh: lane layout
# and the invariant that every planned lane is named by a required check.
#
# Usage: scripts/test-ci-go-plan.sh
set -uo pipefail

cd "$(git rev-parse --show-toplevel)" || exit 2

fail=0
checks=0

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
n_cases=0

# run <label> <env-assignment|-> <expect>... -- <path>...
# Each expect is key=value (exact output line) or has:lane / lacks:lane
# (lane list) or check:Test (name) / nocheck:Test (name) (required checks).
# Cases run concurrently (PLAN_TEST_JOBS, default 8); PLAN_TEST_FILTER is a
# regex on the label to run a subset locally.
run() {
	if [ -n "${PLAN_TEST_FILTER:-}" ] && ! [[ "$1" =~ $PLAN_TEST_FILTER ]]; then
		return
	fi
	n_cases=$((n_cases + 1))
	local idx=$n_cases
	(
		# shellcheck disable=SC2030 # per-case subshell; the count is handed back through a file
		checks=0
		run_case "$@"
		echo "$checks" >"$tmp/$idx.checks"
	) >"$tmp/$idx.out" 2>&1 &
	while [ "$(jobs -rp | wc -l)" -ge "${PLAN_TEST_JOBS:-8}" ]; do sleep 0.2; done
}

collect() {
	local f
	wait
	for f in "$tmp"/*.out; do
		[ -s "$f" ] || continue
		cat "$f"
		fail=1
	done
	for f in "$tmp"/*.checks; do
		# shellcheck disable=SC2031
		[ -f "$f" ] && checks=$((checks + $(cat "$f")))
	done
}

run_case() {
	local label="$1" env_kv="$2"
	shift 2
	local expects=()
	while [ "$#" -gt 0 ] && [ "$1" != "--" ]; do
		expects+=("$1")
		shift
	done
	shift
	local out
	if [ "$env_kv" = "-" ]; then
		out="$(printf '%s\n' "$@" | scripts/ci-go-plan.sh --files 2>/dev/null)"
	else
		# shellcheck disable=SC2086 # env_kv is one or more KEY=value words
		out="$(printf '%s\n' "$@" | env $env_kv scripts/ci-go-plan.sh --files 2>/dev/null)"
	fi
	local lanes line_checks e
	lanes=" $(sed -n 's/^lanes=//p' <<<"$out") "
	line_checks="$(sed -n -e 's/^api_checks=//p' -e 's/^rest_checks=//p' <<<"$out")"
	for e in "${expects[@]}"; do
		checks=$((checks + 1))
		case "$e" in
		has:*) [[ "$lanes" == *" ${e#has:} "* ]] || { echo "FAIL $label: lane ${e#has:} missing (lanes:$lanes)"; fail=1; } ;;
		lacks:*) [[ "$lanes" != *" ${e#lacks:} "* ]] || { echo "FAIL $label: lane ${e#lacks:} present (lanes:$lanes)"; fail=1; } ;;
		check:*) grep -qF "\"${e#check:}\"" <<<"$line_checks" || { echo "FAIL $label: check ${e#check:} missing"; fail=1; } ;;
		nocheck:*) ! grep -qF "\"${e#nocheck:}\"" <<<"$line_checks" || { echo "FAIL $label: check ${e#nocheck:} present"; fail=1; } ;;
		*) grep -qxF "$e" <<<"$out" || { echo "FAIL $label: want line $e"; fail=1; } ;;
		esac
	done
	# Every lane must be gated by a required check, or it could fail unseen.
	local lane
	# shellcheck disable=SC2013 # lane names never contain spaces
	for lane in $(sed -n 's/^lanes=//p' <<<"$out"); do
		checks=$((checks + 1))
		grep -qF "\"Test ($lane)\"" <<<"$line_checks" || { echo "FAIL $label: lane $lane has no required check"; fail=1; }
	done
}

run "docs only" - "scope=none" "has_tests=false" -- docs/ci.md README.md
run "docs read by a Go test run that test" - "scope=some" "has_tests=true" -- docs/use-any-ci.md
run "api change is sharded and gated" - "scope=some" has:api-1 has:api-4 check:"Test (api-1)" -- internal/api/apps.go
run "go.mod is a full run" - "scope=all" has:api-1 has:docker has:rest check:"Test (docker)" check:"Test (rest)" -- go.mod
run "additive migration scopes to the store and its table users" - "scope=some" lacks:api-1 -- internal/store/migrations/0404_database_network_rule_notes.sql
run "data-rewriting migration is a full run" - "scope=all" has:api-1 -- internal/store/migrations/0375_global_environments.sql
run "web only has no go lanes" - "scope=none" "has_tests=false" -- web/src/App.tsx
run "moved packaging and release-please files plan no go lanes" - "scope=none" "has_tests=false" -- .github/release-please/release-please-config.json deploy/packaging/nfpm/agent.yaml
run "image Dockerfile change runs the module guard" - "scope=some" "has_tests=true" -- deploy/docker/Dockerfile.levelrail
run "full run shards rest" "CI_REST_SHARDS=3" has:rest has:rest-2 has:rest-3 lacks:rest-4 check:"Test (rest-2)" check:"Test (rest-3)" -- go.mod
run "one rest shard keeps one lane" "CI_REST_SHARDS=1" has:rest lacks:rest-2 -- go.mod
run "small change stays in one lane" "CI_SMALL_LANE_MAX=1000" has:rest lacks:rest-2 lacks:docker -- internal/spec/discover.go

collect

# Across all lanes of a full run every package appears exactly once (api shards count once).
checks=$((checks + 1))
planned="$(CI_REST_SHARDS=3 scripts/ci-go-plan.sh --full 2>/dev/null | sed -n 's/^matrix=//p' |
	jq -r '.include | unique_by(if .lane | startswith("api-") then "api" else .lane end)[].packages | split(" ")[]' |
	LC_ALL=C sort)"
all_pkgs="$(go list -e -f '{{.ImportPath}}' ./... | LC_ALL=C sort)"
if [ "$planned" != "$all_pkgs" ]; then
	echo "FAIL rest shards: planned packages differ from ./... (< planned, > ./...)"
	diff <(echo "$planned") <(echo "$all_pkgs")
	fail=1
fi

# Whole-tree scanners are selected by any non-test Go change, never by docs.
expect_pkg() { # label want(yes|no) pkg path...
	local label="$1" want="$2" pkg="$3" out
	shift 3
	checks=$((checks + 1))
	out="$(printf '%s\n' "$@" | scripts/affected-go-packages.sh --stdin 2>/dev/null)"
	if grep -qxF "$pkg" <<<"$out"; then
		[ "$want" = yes ] || { echo "FAIL $label: $pkg selected"; fail=1; }
	else
		[ "$want" = no ] || { echo "FAIL $label: $pkg missing"; fail=1; }
	fi
}
guard=github.com/glincker/levelrail/test/execgate
expect_pkg "go change selects execgate" yes "$guard" internal/spec/discover.go
expect_pkg "test-only change skips execgate" no "$guard" internal/spec/discover_test.go
expect_pkg "docs change skips execgate" no "$guard" docs/ci.md

if [ "$fail" -ne 0 ]; then
	echo "test-ci-go-plan: FAILED"
	exit 1
fi
echo "test-ci-go-plan: $checks checks passed"
