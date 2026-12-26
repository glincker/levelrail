#!/usr/bin/env bash
# Runs a command with extra swap, printing memory and disk samples into the live
# step log, so the lines before a runner shutdown show whether memory or disk ran out.
#
# Usage: scripts/ci-mem-guard.sh <command> [args...]
# Environment: CI_SWAP_GB (default 8, 0 disables), CI_SAMPLE_SECONDS (default 15)
set -uo pipefail

swap_gb="${CI_SWAP_GB:-8}"
every="${CI_SAMPLE_SECONDS:-15}"

add_swap() {
	[ "$swap_gb" -gt 0 ] && [ "$(uname -s)" = Linux ] && [ -n "${GITHUB_ACTIONS:-}" ] || return 0
	local dir=/
	[ -d /mnt ] && dir=/mnt
	local file="${dir%/}/levelrail-swap" free_gb
	[ -e "$file" ] && return 0
	free_gb="$(df -BG --output=avail "$dir" | tail -n1 | tr -dc '0-9')"
	# Leave room for the build cache, a full disk kills the job too.
	if [ "${free_gb:-0}" -lt $((swap_gb + 6)) ]; then
		echo "[mem] not adding swap: only ${free_gb:-0}G free on $dir"
		return 0
	fi
	sudo fallocate -l "${swap_gb}G" "$file" && sudo chmod 600 "$file" &&
		sudo mkswap "$file" >/dev/null && sudo swapon "$file" ||
		echo "[mem] could not add swap, continuing without it"
}

sample() {
	while true; do
		echo "[mem] $(date -u +%H:%M:%S)" \
			"$(free -m | awk '/^Mem:/ {printf "used=%sM avail=%sM", $3, $7} /^Swap:/ {printf " swap=%s/%sM", $3, $2}')" \
			"disk_free=$(df -h --output=avail / /mnt 2>/dev/null | tail -n +2 | tr -d ' ' | paste -sd, -)" \
			"pressure=$(awk '/^full/ {print $2}' /proc/pressure/memory 2>/dev/null)" \
			"oom_kills=$(awk '/^oom_kill / {print $2}' /proc/vmstat 2>/dev/null)" \
			"top=$(ps -eo rss=,comm= --sort=-rss | head -n3 | awk '{printf "%s:%dM,", $2, $1 / 1024}')"
		sleep "$every"
	done
}

add_swap
sampler=""
if command -v free >/dev/null; then
	sample &
	sampler=$!
	trap 'kill "$sampler" 2>/dev/null' EXIT
fi

"$@"
