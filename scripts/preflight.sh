#!/usr/bin/env bash
# Maps changed files to the fast repo-wide guards that cover them and runs only
# those, so a push does not learn about a guard from CI.
# Usage: scripts/preflight.sh [--base <ref>] [--all] [--plan] [--stdin]
#   --base <ref>  diff against this ref (default: origin/release/v0.9.0, then origin/main)
#   --all         run every guard regardless of the diff
#   --plan        print the guards the files select and exit (no run)
#   --stdin       read the changed-file list from stdin instead of git
#   --only <id>   run just this guard (still selected by id, not by the diff)
# Env: PREFLIGHT_BUDGET_SECONDS (default 90), PREFLIGHT_DEFAULT_BASE,
#   PREFLIGHT_SKIP_GUARDS (space separated ids a caller already ran).
# The codegen guard is selected from scripts/regen/manifest.yaml, not from a regex here.
set -uo pipefail

# Mapping table: "<extended regex on a changed path>|<guard id>". One line per rule.
# A new guard is one line here plus one case in guard_cmd below.
RULES=(
	'^(cmd/levelrail-cli/|internal/clitree/)|clitree'
	'^(internal/catalog/|web/src/lib/templateLogos\.ts$|web/src/lib/templateLogos\.test\.ts$|stacks/)|catalog'
	'^(internal/catalog/|web/src/lib/templateLogos\.ts$|stacks/)|logos'
	'^(internal/catalog/|stacks/|scripts/validate-templates/)|validate-templates'
	'(\.go$|^go\.mod$|^go\.sum$)|fanin'
	'(\.go$|^go\.mod$|^go\.sum$)|execgate'
	'^internal/runtimesettings/|runtimesettings'
	'^(internal/agentupdate/|internal/selfupgrade/|internal/nodeinsight/|cmd/levelrail-agent/|proto/agent/|\.github/workflows/release\.yml$|\.goreleaser|test/agentupdateguard/)|agentupdate'
	'^web/src/(locales|i18n)/|locales'
	'^web/src/(locales|i18n)/|localecheck'
	'^docs/|docs'
	'^(scripts/idle-footprint|scripts/perf-budget\.txt|scripts/check-perf-budget\.sh|web/vite\.config\.ts|web/embed|web/vite-plugins/)|perfbudget'
)
# Guards that run on every invocation.
ALWAYS=(dashes)
# Guards selected by something other than a regex row above.
EXTRA=(codegen)

# Prints the shell command of one guard. Exit 3 from it means "skipped, with a hint".
guard_cmd() {
	case "$1" in
	clitree) echo "go test ./cmd/levelrail-cli -run 'CommandTree|HelpText|Console|JSONCoverage'" ;;
	catalog) echo "go test ./internal/catalog -short" ;;
	logos) echo "if [ -d web/node_modules ]; then cd web && node_modules/.bin/vitest run src/lib/templateLogos.test.ts; else echo 'hint: web/node_modules missing, run scripts/dev-bootstrap.sh to check template logos'; exit 3; fi" ;;
	validate-templates) echo "go run ./scripts/validate-templates" ;;
	codegen) echo "scripts/regen.sh -check -generators-only $regen_sel" ;;
	fanin) echo "scripts/check-fanin.sh" ;;
	perfbudget) echo "scripts/check-perf-budget.sh" ;;
	execgate) echo "go test ./test/execgate" ;;
	agentupdate) echo "go test ./test/agentupdateguard" ;;
	runtimesettings) echo "go test ./internal/runtimesettings" ;;
	locales) echo "if [ -d web/node_modules ]; then cd web && node_modules/.bin/vitest run src/i18n/localeParity.test.ts src/i18n/locales.test.ts; else echo 'hint: web/node_modules missing, run scripts/dev-bootstrap.sh to check locale parity'; exit 3; fi" ;;
	docs) echo "bash scripts/docs-check.sh --links-only" ;;
	localecheck) echo "scripts/check-locales.sh" ;;
	dashes) echo "scripts/check-dashes.sh" ;;
	*) echo "echo unknown guard $1; exit 2" ;;
	esac
}

# Exit 0 when the manifest says a generator reads or writes one of the paths on stdin.
# A regen that cannot run counts as triggered, so a broken tool never hides a check.
regen_triggered() {
	local f rc
	f="$(mktemp -t levelrail-preflight-paths.XXXXXX)"
	cat >"$f"
	scripts/regen.sh -triggered -paths-file "$f" >/dev/null 2>&1
	rc=$?
	rm -f "$f"
	[ "$rc" -ne 1 ]
}

# Reads changed paths on stdin, prints each selected guard id once, in table order.
select_guards() {
	local files rule re id
	files="$(cat)"
	for id in "${ALWAYS[@]}"; do echo "$id"; done
	for rule in "${RULES[@]}"; do
		re="${rule%|*}"
		id="${rule##*|}"
		if printf '%s\n' "$files" | grep -qE "$re"; then echo "$id"; fi
	done | awk '!seen[$0]++'
	if printf '%s\n' "$files" | regen_triggered; then echo codegen; fi
}

all_guards() {
	local rule
	for rule in "${RULES[@]}"; do echo "${rule##*|}"; done
	printf '%s\n' "${ALWAYS[@]}" "${EXTRA[@]}"
}

base=""
run_all=0
plan_only=0
from_stdin=0
only=""
while [ $# -gt 0 ]; do
	case "$1" in
	--base) base="${2:-}"; shift 2 ;;
	--all) run_all=1; shift ;;
	--plan) plan_only=1; shift ;;
	--stdin) from_stdin=1; shift ;;
	--only) only="${2:-}"; shift 2 ;;
	*) echo "preflight: unknown argument $1" >&2; exit 2 ;;
	esac
done

cd "$(git rev-parse --show-toplevel)" || exit 2
export GOFLAGS="${GOFLAGS:--buildvcs=false}"
# Shared cache key space across worktrees at different paths.
case " $GOFLAGS " in *" -trimpath "*) ;; *) export GOFLAGS="$GOFLAGS -trimpath" ;; esac

if [ "$from_stdin" -eq 1 ]; then
	changed="$(cat)"
else
	if [ -z "$base" ]; then
		for r in "${PREFLIGHT_DEFAULT_BASE:-origin/release/v0.9.0}" origin/main; do
			if git rev-parse --verify --quiet "$r" >/dev/null; then base="$r"; break; fi
		done
	fi
	changed="$(
		{
			if [ -n "$base" ] && mb="$(git merge-base HEAD "$base" 2>/dev/null)"; then git diff --name-only "$mb...HEAD"; fi
			git diff --name-only --cached
			git diff --name-only
		} | sort -u
	)"
fi

if [ "$run_all" -eq 1 ]; then
	guards="$(all_guards | awk '!seen[$0]++')"
else
	guards="$(printf '%s\n' "$changed" | select_guards)"
fi

if [ -n "$only" ]; then
	guards="$only"
fi
for id in ${PREFLIGHT_SKIP_GUARDS:-}; do
	guards="$(printf '%s\n' "$guards" | grep -vxF "$id" || true)"
done

if [ "$plan_only" -eq 1 ]; then
	printf '%s\n' "$guards"
	exit 0
fi

budget="${PREFLIGHT_BUDGET_SECONDS:-90}"
tmp="$(mktemp -d -t levelrail-preflight.XXXXXX)"
trap 'rm -rf "$tmp"' EXIT
start=$SECONDS
# What the codegen guard checks: everything, or the paths this run already computed.
if [ "$run_all" -eq 1 ]; then
	regen_sel="-all"
else
	printf '%s\n' "$changed" >"$tmp/changed"
	regen_sel="-paths-file $tmp/changed"
fi
nfiles=0
[ -n "$changed" ] && nfiles="$(printf '%s\n' "$changed" | wc -l | tr -d ' ')"
echo "preflight: $nfiles changed file(s), base ${base:-none}, budget ${budget}s"

# Runs one guard, recording exit code and seconds in $tmp/<id>.rc.
run_guard() {
	local id="$1" t0 rc
	t0=$SECONDS
	bash -c "$(guard_cmd "$id")" >"$tmp/$id.log" 2>&1
	rc=$?
	echo "$rc $((SECONDS - t0))" >"$tmp/$id.rc"
}

report() {
	local id="$1" rc secs
	read -r rc secs <"$tmp/$id.rc"
	case "$rc" in
	0) printf 'preflight: ran     pass  %-20s %ss\n' "$id" "$secs" ;;
	3) printf 'preflight: skipped hint  %-20s %ss\n' "$id" "$secs"; sed 's/^/             /' "$tmp/$id.log" ;;
	*)
		printf 'preflight: ran     FAIL  %-20s %ss\n' "$id" "$secs"
		tail -n 40 "$tmp/$id.log" | sed 's/^/             /'
		failed=1
		;;
	esac
}

failed=0
# No guard is skipped for time: codegen only reads tracked files (regen -check writes none), so it runs beside the rest.
for id in $guards; do run_guard "$id" & done
wait
for id in $guards; do report "$id"; done

# Guards the diff did not select are listed so a skip is never silent.
notsel=""
for id in $(all_guards | awk '!seen[$0]++'); do
	printf '%s\n' "$guards" | grep -qxF "$id" || notsel="$notsel $id"
done
[ -n "$notsel" ] && echo "preflight: not triggered by this diff:$notsel"

total=$((SECONDS - start))
if [ "$total" -gt "$budget" ]; then
	echo "preflight: took ${total}s, over the ${budget}s budget. Nothing is skipped for time, slow guards are listed above."
fi
if [ "$failed" -ne 0 ]; then
	echo "preflight: FAILED in ${total}s"
	exit 1
fi
echo "preflight: ok in ${total}s"
