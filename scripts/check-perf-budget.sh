#!/usr/bin/env bash
# Static performance budgets from scripts/perf-budget.txt: embedded web asset size
# (only when web/dist is built) and the committed idle footprint baseline.
# Chunk budgets live in web/bundle-budgets.json, not here.
# Usage: scripts/check-perf-budget.sh
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"

# BUDGET_MODE=warn|fail: warn annotates and exits 0; defaults to warn when CI is set, else fail.
budget_mode="${BUDGET_MODE:-${CI:+warn}}"

budget=scripts/perf-budget.txt
baseline=scripts/idle-footprint-baseline.json
fail=0

max_of() { awk -v k="$1" '$1 == k { print $2 }' "$budget"; }

# check <key> <value>: fails when value exceeds the budget for key.
check() {
	local max
	max="$(max_of "$1")"
	[ -n "$max" ] || return 0
	if awk -v v="$2" -v m="$max" 'BEGIN { exit !(v > m) }'; then
		echo "perf budget exceeded: $1 is $2 (budget $max)"
		if [ "$budget_mode" = warn ]; then
			echo "::warning::perf budget exceeded: $1 is $2 (budget $max)"
		else
			fail=1
		fi
	fi
}

# Bytes the binary embeds, not disk blocks: du rounds thousands of small chunks up
# to whole blocks. Summing per-file lines also survives find splitting into batches.
dist_bytes() { # <dir> [extension]: all files, or one extension with its .br/.gz siblings
	local dir="$1" e="${2:-}"
	if [ -z "$e" ]; then set -- -name '*'; else set -- \( -name "*.$e" -o -name "*.$e.br" -o -name "*.$e.gz" \); fi
	find "$dir" -type f "$@" -exec wc -c {} + 2>/dev/null | awk '$2 != "total" { t += $1 } END { print t + 0 }'
}

if [ -d web/dist ]; then
	# Measure what releases embed: a copy packed by the same step the release build runs.
	measured=web/dist
	if [ -f web/scripts/pack-embed.mjs ] && command -v node >/dev/null 2>&1; then
		packdir="$(mktemp -d)"
		trap 'rm -rf "$packdir"' EXIT
		cp -R web/dist "$packdir/dist"
		node web/scripts/pack-embed.mjs "$packdir/dist" >/dev/null
		measured="$packdir/dist"
	fi
	check web_dist_mb "$(dist_bytes "$measured" | awk '{ printf "%.1f", $1 / 1048576 }')"
	for ext in js css svg; do
		check "embedded_${ext}_kb" "$(dist_bytes "$measured" "$ext" | awk '{ printf "%.0f", $1 / 1024 }')"
	done
fi

if [ -f "$baseline" ] && command -v jq >/dev/null 2>&1; then
	# Worst row across the baseline scenarios.
	for pair in rss_mb:idle_rss_mb goroutines:idle_goroutines loops:idle_loops cpu_percent:idle_cpu_pct; do
		field="${pair%%:*}"
		key="${pair##*:}"
		check "$key" "$(jq -r "[.[].$field] | max" "$baseline")"
	done
fi

# Opt in with PERF_VITALS=1 and PERF_VITALS_URL (a running server); also run by regen, so both are required.
if [ "${PERF_VITALS:-}" = 1 ] && [ -n "${PERF_VITALS_URL:-}" ]; then
	node scripts/perf-vitals.mjs "$PERF_VITALS_URL" || fail=1
fi

[ "$fail" -eq 0 ] && echo "perf budget: ok"
[ "$fail" -eq 0 ] || echo "see which file to edit and the exact line: go run ./scripts/regen -explain-budget"
exit "$fail"
