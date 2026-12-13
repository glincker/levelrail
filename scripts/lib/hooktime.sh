#!/bin/bash
# Per-step timing and merge-commit detection shared by the git hooks. Source it.
# Steps are reported slowest first so a slow hook names its own cause.

_hook_steps=()
_hook_cur=""
_hook_cur_start=0

# HOOK_NOW_CMD is overridable so a fixture can assert exact durations.
hook_now() { ${HOOK_NOW_CMD:-date +%s}; }

# hook_step <label> closes the previous step, prints the label as the new header and opens it.
hook_step() {
	hook_step_end
	_hook_cur="$1"
	_hook_cur_start="$(hook_now)"
	echo "pre-commit: $1"
}

hook_step_end() {
	[ -n "$_hook_cur" ] || return 0
	_hook_steps+=("$(( $(hook_now) - _hook_cur_start )) $_hook_cur")
	_hook_cur=""
}

# hook_time_report prints "<seconds>s <step>" rows, slowest first, and the total.
hook_time_report() {
	hook_step_end
	[ "${#_hook_steps[@]}" -gt 0 ] || return 0
	local total=0 row secs
	echo "hook time report (seconds per step, slowest first):"
	while IFS= read -r row; do
		secs="${row%% *}"
		total=$((total + secs))
		echo "  ${secs}s ${row#* }"
	done < <(printf '%s\n' "${_hook_steps[@]}" | sort -rn -s -k1,1)
	echo "  ${total}s total"
}

# hook_is_merge_commit succeeds for a commit that concludes a merge. A merge
# that needed manual edits (staged Go files beyond what the merge brought in)
# is still linted, so only a clean merge skips it.
hook_is_merge_commit() {
	local gitdir
	gitdir="$(git rev-parse --git-dir 2>/dev/null)" || return 1
	[ -f "$gitdir/MERGE_HEAD" ] || return 1
	# Conflicted merges leave a MERGE_MSG with a Conflicts section.
	! grep -q '^# Conflicts:' "$gitdir/MERGE_MSG" 2>/dev/null
}
