#!/usr/bin/env bash
# Runs one slow package's `go test -short` as parallel shards of one compiled binary.
# internal/store alone is ~170s serial on every push and is the tail of the hook.
# Usage: scripts/test-shard-pkg.sh <pkg dir, repo relative> [shards]
# Env: LEVELRAIL_PUSH_PKG_SHARDS (default 4), TEST_FAST_TIMEOUT (default 30m).
set -uo pipefail
root="$(git rev-parse --show-toplevel)" || exit 2
cd "$root" || exit 2
case " ${GOFLAGS:-} " in *" -trimpath "*) ;; *) export GOFLAGS="${GOFLAGS:+$GOFLAGS }-trimpath" ;; esac
# shellcheck source=scripts/lib/slot.sh
. scripts/lib/slot.sh
# One slot for compile plus all shards, same pattern as test-fast.sh.
# shellcheck disable=SC2031 # the flag is set inside slot_run's subshell on purpose
if [ -z "${LEVELRAIL_SLOT_HELD:-}" ]; then
	slot_run gotest-shard "$0" "$@"
	exit $?
fi

pkg="${1:?usage: test-shard-pkg.sh <pkg dir> [shards]}"
shards="${2:-${LEVELRAIL_PUSH_PKG_SHARDS:-4}}"
timeout="${TEST_FAST_TIMEOUT:-30m}"
case "$shards" in '' | *[!0-9]*) shards=4 ;; esac
[ "$shards" -ge 1 ] || shards=1
work="$(mktemp -d -t levelrail-shard-pkg.XXXXXX)"
ok=0
trap '[ "$ok" -eq 1 ] && rm -rf "$work"' EXIT

if ! go test -c -o "$work/pkg.test" "./$pkg" 2>"$work/compile.log"; then
	cat "$work/compile.log"
	exit 1
fi
names="$(cd "$pkg" && "$work/pkg.test" -test.list '.*' | grep -E '^(Test|Example|Fuzz)' | sort)"
# Same quarantine skip as test-fast.sh and ci-go-test.sh.
if [ -f .github/flaky-tests.txt ]; then
	while read -r qpkg qtest _; do
		case "$qpkg" in '' | '#'*) continue ;; esac
		[ "$qpkg" = "github.com/glincker/levelrail/$pkg" ] || continue
		names="$(grep -vxF "$qtest" <<<"$names" || true)"
	done <.github/flaky-tests.txt
fi
count="$(grep -c . <<<"$names" || true)"
if [ "${count:-0}" -eq 0 ]; then
	echo "test-shard-pkg: $pkg has no tests"
	ok=1
	exit 0
fi
# Below ~40 tests per shard the process start costs more than it saves.
max_useful=$(((count + 39) / 40))
[ "$shards" -gt "$max_useful" ] && shards="$max_useful"
start="$(date +%s)"
pids=()
i=1
while [ "$i" -le "$shards" ]; do
	mine="$(scripts/ci-shard-names.sh "$i" "$shards" <<<"$names" | paste -sd'|' -)"
	if [ -n "$mine" ]; then
		mkdir -p "$work/tmp-$i"
		(
			cd "$pkg" || exit 2
			TMPDIR="$work/tmp-$i" "$work/pkg.test" -test.short -test.timeout "$timeout" -test.run "^($mine)\$" >"$work/s-$i.log" 2>&1
		) &
		pids+=("$!")
	fi
	i=$((i + 1))
done
status=0
idx=0
for pid in "${pids[@]}"; do
	idx=$((idx + 1))
	if ! wait "$pid"; then
		status=1
		echo "FAILED: $pkg shard $idx/$shards"
		{
			awk '/^[[:space:]]*--- FAIL/ {p=1; print; next} p && /^[[:space:]]/ {print; next} {p=0}' "$work/s-$idx.log"
			grep -E '^(panic:|FAIL|fatal error:|.*test timed out)' "$work/s-$idx.log"
		} | head -n 150
	fi
done
elapsed=$(($(date +%s) - start))
if [ "$status" -eq 0 ]; then
	ok=1
	echo "ok  	github.com/glincker/levelrail/$pkg	${elapsed}s ($count tests over $shards process(es))"
else
	echo "FAIL	github.com/glincker/levelrail/$pkg	${elapsed}s, logs kept in $work"
fi
exit "$status"
