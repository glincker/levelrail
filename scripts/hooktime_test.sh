#!/usr/bin/env bash
# Checks the hook time report with a fake clock and merge-commit detection in a scratch repo.
# Usage: scripts/hooktime_test.sh
set -uo pipefail
cd "$(dirname "$0")/.." || exit 2
# shellcheck source=scripts/lib/hooktime.sh
. scripts/lib/hooktime.sh

fail=0
check() { [ "$2" = "$3" ] || { echo "FAIL: $1 want '$2' got '$3'"; fail=1; }; }

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
printf '100\n102\n102\n112\n' >"$tmp/clock"
fake_now() { local t; t="$(head -n1 "$tmp/clock")"; sed -i.bak 1d "$tmp/clock"; echo "$t"; }
export HOOK_NOW_CMD=fake_now

hook_step "gofmt" >/dev/null
hook_step "lint" >/dev/null
report="$(hook_time_report)"
want="hook time report (seconds per step, slowest first):
  10s lint
  2s gofmt
  12s total"
check "report" "$want" "$report"

git init -q "$tmp/repo"
(
	cd "$tmp/repo" || exit 1
	git config user.email t@example.invalid && git config user.name t
	. "$OLDPWD/scripts/lib/hooktime.sh"
	hook_is_merge_commit && echo "FAIL: no merge in progress"
	gd="$(git rev-parse --git-dir)"
	echo abc >"$gd/MERGE_HEAD"
	hook_is_merge_commit || echo "FAIL: clean merge must skip lint"
	printf 'Merge x\n\n# Conflicts:\n#\ta.go\n' >"$gd/MERGE_MSG"
	hook_is_merge_commit && echo "FAIL: conflicted merge must still lint"
	exit 0
) >"$tmp/sub.out" 2>&1
grep -q FAIL "$tmp/sub.out" && { cat "$tmp/sub.out"; fail=1; }

[ "$fail" -eq 0 ] && echo "hooktime_test: ok"
exit "$fail"
