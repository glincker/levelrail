#!/bin/sh
# Ratchet for UI tells in web/src: counts per rule may not rise above the baseline.
# LEVELRAIL_UI_TELLS_MODE: ratchet (default), strict (any hit fails), off.
# LEVELRAIL_UI_TELLS_BASELINE: baseline path override. --write-baseline regenerates it.
set -eu

root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"

mode=${LEVELRAIL_UI_TELLS_MODE:-ratchet}
baseline=${LEVELRAIL_UI_TELLS_BASELINE:-scripts/ui-tells-baseline.txt}
write=0
[ "${1:-}" = "--write-baseline" ] && write=1

case "$mode" in
off)
	echo "ui-tells: skipped (mode off)"
	exit 0
	;;
ratchet | strict) ;;
*)
	echo "ui-tells: unknown LEVELRAIL_UI_TELLS_MODE '$mode'" >&2
	exit 2
	;;
esac

# Pattern and path-exclusion regex per rule (single source for both scopes).
spec() {
	exclude='^$'
	case "$1" in
	uppercase_tracking) pattern='uppercase.*tracking-|tracking-.*uppercase' ;;
	tiny_text) pattern='text-\[(9|10|11|12)px\]' ;;
	raw_palette)
		pattern='(text|bg|border|ring)-(red|amber|yellow|green|emerald|blue|sky|orange)-[0-9]'
		exclude='^web/src/components/kit/tone\.ts$|^web/src/components/ui/badge\.tsx$'
		;;
	color_literal)
		pattern='#[0-9a-fA-F]{3,8}\b|rgb\('
		exclude='^web/src/index\.css$|^web/src/styles/[^/]*-tokens\.css$'
		;;
	arbitrary_rounded) pattern='rounded-\[' ;;
	# Cards and rows must not jump on hover: no translate or scale on hover, group hover included.
	hover_motion) pattern='hover:-?(translate|scale)|hover:\[(transform|translate|scale)' ;;
	esac
}

# Counts matching lines, minus any file path matching the exclusion regex.
count_for() {
	spec "$1"
	{ grep -rnE --include='*.tsx' --include='*.ts' --include='*.css' -e "$pattern" web/src 2>/dev/null || true; } |
		cut -d: -f1 | { grep -vE "$exclude" || true; } | wc -l | tr -d ' '
}

rules="uppercase_tracking tiny_text raw_palette color_literal arbitrary_rounded hover_motion"

if [ "$write" = 1 ]; then
	: >"$baseline"
	for r in $rules; do
		echo "$r $(count_for "$r")" >>"$baseline"
	done
	echo "ui-tells: baseline written to $baseline"
	exit 0
fi

# Staged scope (pre-commit): a rule fails only when a staged file has more hits
# than its HEAD version. Reads only the commit's files, so unrelated dirty files
# in a shared tree never block it and the cost does not grow with the codebase.
if [ "${LEVELRAIL_UI_TELLS_SCOPE:-}" = "staged" ]; then
	status=0
	files=$(git diff --cached --name-only --diff-filter=ACMR -- web/src | grep -E '\.(tsx|ts|css)$' || true)
	for r in $rules; do
		spec "$r"
		worse=""
		for f in $files; do
			printf '%s\n' "$f" | grep -qE "$exclude" && continue
			new=$(git show ":$f" | grep -cE -e "$pattern" || true)
			old=$(git show "HEAD:$f" 2>/dev/null | grep -cE -e "$pattern" || true)
			[ "$new" -gt "$old" ] && worse="$worse $f"
		done
		if [ -n "$worse" ] && [ "$mode" != "off" ]; then
			echo "ui-tells: $r rises in:$worse"
			status=1
		fi
	done
	[ "$status" = 0 ] && echo "ui-tells: staged files add no new tells"
	exit "$status"
fi

status=0
for r in $rules; do
	n=$(count_for "$r")
	base=0
	if [ "$mode" = "ratchet" ]; then
		[ -f "$baseline" ] || {
			echo "ui-tells: baseline $baseline missing" >&2
			exit 2
		}
		base=$(awk -v k="$r" '$1 == k { print $2 }' "$baseline")
		base=${base:-0}
	fi
	if [ "$n" -gt "$base" ]; then
		verdict=fail
		status=1
	else
		verdict=ok
	fi
	echo "ui-tells: $r count=$n baseline=$base $verdict"
done
exit "$status"
