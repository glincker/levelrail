#!/usr/bin/env bash
# Mirrors the CI lanes for the files you changed, one PASS/FAIL/SKIP line per lane.
# Usage: scripts/check-local.sh [--base <ref>] [--fast]
#   --base <ref>  diff base (default: closest origin/release/*, then origin/main)
#   --fast        skip lint and typecheck, run only tests and guards
# Env: LEVELRAIL_HOOK_LINT_TIMEOUT (default 25m), LEVELRAIL_CHECK_LOG_LINES (default 30)
set -uo pipefail
cd "$(git rev-parse --show-toplevel)" || exit 2

base="" fast=0
while [ $# -gt 0 ]; do
	case "$1" in
	--base) base="${2:-}"; shift 2 ;;
	--fast) fast=1; shift ;;
	*) echo "usage: scripts/check-local.sh [--base <ref>] [--fast]" >&2; exit 2 ;;
	esac
done
if [ -z "$base" ]; then
	for r in $(git for-each-ref --format='%(refname:short)' 'refs/remotes/origin/release/*') origin/main; do
		git rev-parse --verify --quiet "$r" >/dev/null || continue
		mb="$(git merge-base HEAD "$r" 2>/dev/null)" || continue
		n="$(git rev-list --count "$mb..HEAD")"
		if [ -z "${best:-}" ] || [ "$n" -lt "$best_n" ]; then best="$r"; best_n="$n"; fi
	done
	base="${best:-origin/main}"
fi

changed="$(
	{
		git diff --name-only --diff-filter=ACMR "$base"...HEAD
		git diff --name-only --diff-filter=ACMR
		git diff --name-only --diff-filter=ACMR --cached
		git ls-files --others --exclude-standard
	} | sort -u
)"
go_dirs="$(printf '%s\n' "$changed" | grep '\.go$' | grep -v -e '^kit/' -e '^coreapi/' -e '^integrations/' | xargs -n1 dirname 2>/dev/null | sort -u | sed 's#^#./#')"
web_files="$(printf '%s\n' "$changed" | grep -E '^web/src/.*\.(ts|tsx)$' | grep -v routeTree.gen | sed 's#^web/##')"

fails=0
lane() { # <name> <cmd...>; prints one line, shows the log tail only on failure
	local name="$1" log start rc
	shift
	log="$(mktemp)"
	start="$(date +%s)"
	"$@" >"$log" 2>&1
	rc=$?
	if [ "$rc" -eq 0 ]; then
		printf 'PASS  %-18s %ss\n' "$name" "$(($(date +%s) - start))"
	else
		printf 'FAIL  %-18s %ss\n' "$name" "$(($(date +%s) - start))"
		tail -n "${LEVELRAIL_CHECK_LOG_LINES:-30}" "$log" | sed 's/^/      /'
		fails=$((fails + 1))
	fi
	rm -f "$log"
}
skip() { printf 'SKIP  %-18s %s\n' "$1" "$2"; }

echo "check-local: base $base, $(printf '%s\n' "$changed" | grep -c .) changed files"

if [ -z "$go_dirs" ]; then
	skip go-lint "no changed Go packages"
	skip go-test "no changed Go packages"
elif [ "$fast" -eq 1 ]; then
	skip go-lint "--fast"
elif command -v golangci-lint >/dev/null; then
	# shellcheck disable=SC2086
	lane go-lint golangci-lint run --timeout="${LEVELRAIL_HOOK_LINT_TIMEOUT:-25m}" --allow-parallel-runners --new-from-rev="$base" $go_dirs
else
	# shellcheck disable=SC2086
	lane go-vet go vet $go_dirs
fi
[ -z "$go_dirs" ] || lane go-test scripts/test-slice.sh "$base"

if [ -z "$web_files" ]; then
	skip web "no changed web files"
elif [ ! -x web/node_modules/.bin/tsc ]; then
	skip web "web/node_modules missing, create it: scripts/dev-bootstrap.sh (or: cd web && npm ci)"
elif ! scripts/ensure-route-tree.sh >/dev/null 2>&1; then
	skip web "web/src/routeTree.gen.ts missing, create it: node scripts/gen-route-tree.mjs"
else
	[ "$fast" -eq 1 ] && skip web-typecheck "--fast" || lane web-typecheck sh -c 'cd web && node_modules/.bin/tsc -b'
	# shellcheck disable=SC2086
	lane web-vitest sh -c "cd web && node_modules/.bin/vitest related --run $web_files"
fi

glog="$(mktemp)"
printf '%s\n' "$changed" | scripts/preflight.sh --base "$base" --stdin >"$glog" 2>&1
if [ "$?" -eq 0 ]; then
	printf 'PASS  %-18s %s guard(s) ran\n' guards "$(grep -c 'ran     pass' "$glog")"
else
	printf 'FAIL  %-18s\n' guards
	grep 'FAIL' "$glog" | sed 's/^/      /'
	tail -n "${LEVELRAIL_CHECK_LOG_LINES:-30}" "$glog" | sed 's/^/      /'
	fails=$((fails + 1))
fi
rm -f "$glog"

if [ "$fails" -eq 0 ]; then echo "check-local: all lanes passed"; else echo "FAILED: $fails lane(s), see FAIL lines above"; exit 1; fi
