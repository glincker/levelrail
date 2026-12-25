#!/usr/bin/env bash
# Prints this module's Go packages affected by a diff: every package with a
# changed file (including non-Go files it embeds or its tests read), plus
# every package whose build or tests transitively import one of those.
# A change only visible to a package's own tests (_test.go, testdata/, a
# file only its tests read) selects that package alone, not its dependents.
# nightly.yml's full run is the safety net for anything this under-selects.
#
# Usage: scripts/affected-go-packages.sh [base-ref]      diff base-ref...HEAD
#        scripts/affected-go-packages.sh --stdin         changed paths on stdin
#        scripts/affected-go-packages.sh --stdin --seeds changed package dirs only, no Go toolchain needed
# Output: one import path per line, or the single line "ALL" when the diff
# touched something the import graph can't scope (go.mod, go.sum, a
# destructive store migration, this script). Nothing at all when no Go package
# is affected.

set -euo pipefail

cd "$(git rev-parse --show-toplevel)"

SEEDS_ONLY=false
if [ "${1:-}" = "--stdin" ]; then
	[ "${2:-}" = "--seeds" ] && SEEDS_ONLY=true
	mapfile -t CHANGED_FILES
else
	BASE_REF="${1:-origin/main}"
	mapfile -t CHANGED_FILES < <(git diff --name-only --diff-filter=ACDMR "${BASE_REF}...HEAD" 2>/dev/null || true)
fi

[ "${#CHANGED_FILES[@]}" -gt 0 ] || exit 0

UNSCOPABLE_PATTERN='^(go\.mod|go\.sum|kit/go\.mod|kit/go\.sum|scripts/affected-go-packages\.sh)$'
# Whole-tree scanners have no import edge to what they scan, so a diff that
# can break one must select it by hand (scripts/ci-guards.txt).
GUARDS_FILE=scripts/ci-guards.txt
# Too common to map a change to the Go files that mention them by name.
GENERIC_NAMES='^(README\.md|index\.md|Dockerfile|package\.json|package-lock\.json|LICENSE|Makefile|\.gitignore|\.dockerignore)$'

# AFFECTED_FULL=1 is the escape hatch: select everything.
if [ "${AFFECTED_FULL:-}" = 1 ]; then
	echo ALL
	exit 0
fi

for f in "${CHANGED_FILES[@]}"; do
	if [[ "$f" =~ $UNSCOPABLE_PATTERN ]]; then
		echo "ALL"
		exit 0
	fi
done

# Builtins only in the per-file paths: a fork per file is minutes on big diffs.
declare -A HAS_GO=() LITERAL_NAMES=()
FIXED_NAMES=()
has_go() {
	if [ -z "${HAS_GO[$1]:-}" ]; then
		if compgen -G "$1/*.go" >/dev/null; then HAS_GO[$1]=y; else HAS_GO[$1]=n; fi
	fi
	[ "${HAS_GO[$1]}" = y ]
}
parent_dir() { # path; result in DIR
	DIR=.
	if [[ "$1" == */* ]]; then DIR="${1%/*}"; fi
}

module_path="$(head -n1 go.mod | awk '{print $2}')"
declare -A SEED_DIRS=() TEST_SEED_DIRS=() KIT_IMPORTS=()
add_seed() { # dir [test]
	case "$1" in
	tools | tools/* | integrations/terraform-provider | integrations/terraform-provider/*) return ;; # separate modules, see ci.yml
	kit | kit/*)
		# Nested module: go list from the root can't resolve its dirs, but root
		# packages import it, so the import path still seeds the dependents walk.
		[ "${2:-}" = test ] || KIT_IMPORTS["$module_path/$1"]=1
		return
		;;
	esac
	[ -d "$1" ] || return 0
	if [ "${2:-}" = test ]; then
		TEST_SEED_DIRS["./$1"]=1
	else
		SEED_DIRS["./$1"]=1
	fi
}

# Additive DDL (new tables, indexes, columns) can only change the packages
# whose Go code names the table, so those and the store's own tests are
# enough. Anything else (drop, rename, update, delete, trigger, view) can
# change existing behavior everywhere: ALL.
migration_seed() {
	local f="$1" sql tables created t hit
	[ -f "$f" ] || { echo ALL; exit 0; }
	sql="$(sed -E 's/--.*$//' "$f" | tr '[:upper:]' '[:lower:]')"
	if grep -qE '(^|;)[[:space:]]*(drop|update|delete|replace)[[:space:]]|\brename\b|\bdrop (column|constraint)\b|\bcreate (temp |temporary )?view\b' <<<"$sql"; then
		echo ALL
		exit 0
	fi
	# A trigger is additive only when it guards a table this migration creates.
	created="$(grep -oE 'create table( if not exists)?[[:space:]]+[a-z0-9_"]+' <<<"$sql" | awk '{print $NF}' | tr -d '"' || true)"
	while IFS= read -r t; do
		[ -n "$t" ] || continue
		grep -qxF "$t" <<<"$created" || { echo ALL; exit 0; }
	done < <(grep -oE '(before|after|instead of)[[:space:]]+(insert|update|delete)([[:space:]]+of[[:space:]]+[a-z0-9_, ]+)?[[:space:]]+on[[:space:]]+[a-z0-9_"]+' <<<"$sql" | awk '{print $NF}' | tr -d '"' || true)
	tables="$(grep -oE '(create table( if not exists)?|alter table|create (unique )?index( if not exists)? [a-z0-9_]+ on|insert( or [a-z]+)? into)[[:space:]]+[a-z0-9_"]+' <<<"$sql" | awk '{print $NF}' | tr -d '"' | sort -u || true)"
	if [ -z "$tables" ]; then
		echo ALL
		exit 0
	fi
	add_seed internal/store test
	for t in $tables; do
		while IFS= read -r hit; do
			add_seed "$(dirname "$hit")" test
		done < <(git grep -lw -e "$t" -- '*.go' ':!internal/store/migrations' 2>/dev/null || true)
	done
}

for f in "${CHANGED_FILES[@]}"; do
	case "$f" in
	internal/store/migrations/*.sql)
		migration_seed "$f"
		continue
		;;
	*_test.go)
		parent_dir "$f"
		add_seed "$DIR" test
		continue
		;;
	*.go)
		parent_dir "$f"
		add_seed "$DIR"
		continue
		;;
	.github/* | adr/* | web/*) continue ;;
	deploy/docker/Dockerfile.*)
		# Images only build at release; cmd/levelrail holds the module COPY guard.
		add_seed cmd/levelrail test
		continue
		;;
	test/fixtures/dev-fixtures.yml) ;;
	test/fixtures/*)
		add_seed test/e2e test
		add_seed test/e2e/reconcile test
		continue
		;;
	esac
	# A non-Go file under a package dir (embedded schema, SQL, testdata) is
	# part of that package. Markdown there is almost always prose.
	if [[ "$f" != *.md ]]; then
		parent_dir "$f"
		dir="$DIR"
		while [ "$dir" != "." ] && ! { [ -d "$dir" ] && has_go "$dir"; }; do
			parent_dir "$dir"
			dir="$DIR"
		done
		if [ "$dir" != "." ]; then
			case "$f" in
			*/testdata/*) add_seed "$dir" test ;;
			*) add_seed "$dir" ;;
			esac
			continue
		fi
	fi
	# Outside any package (docs/, root files, proto/): Go files naming it in
	# a string literal, e.g. a test that reads ../../docs/api-reference.md.
	# The name must start at a path boundary so ci.md does not match use-any-ci.md.
	name="${f##*/}"
	[[ "$name" =~ $GENERIC_NAMES ]] && continue
	if [[ "$name" =~ ^[A-Za-z0-9._-]+$ ]]; then
		LITERAL_NAMES[$name]=1
	else
		FIXED_NAMES+=(-e "$name")
	fi
done

# One scan for all names: a git grep per file does not scale. A literal match is
# a segment between two quote characters whose last path element is the name.
grep_hits() {
	if [ "${#LITERAL_NAMES[@]}" -gt 0 ]; then
		git grep -a -E -e '["`]' -- '*.go' 2>/dev/null | LC_ALL=C awk '
			FILENAME != "-" { want[$0] = 1; next }
			{
				i = index($0, ":")
				file = substr($0, 1, i - 1)
				if (file in seen) next
				n = split(substr($0, i + 1), part, /["`]/)
				for (j = 2; j < n; j++) {
					last = part[j]
					sub(/.*\//, "", last)
					if (last in want) { seen[file] = 1; print file; next }
				}
			}
		' <(printf '%s\n' "${!LITERAL_NAMES[@]}") - || true
	fi
	if [ "${#FIXED_NAMES[@]}" -gt 0 ]; then
		git grep -l -F "${FIXED_NAMES[@]}" -- '*.go' 2>/dev/null || true
	fi
}
while IFS= read -r hit; do
	parent_dir "$hit"
	case "$hit" in
	*_test.go) add_seed "$DIR" test ;;
	*) add_seed "$DIR" ;;
	esac
done < <(grep_hits)

if [ "$SEEDS_ONLY" = false ] && [ -f "$GUARDS_FILE" ]; then
	for f in "${CHANGED_FILES[@]}"; do
		case "$f" in
		*_test.go | tools/* | kit/* | integrations/terraform-provider/* | web/*) continue ;;
		*.go)
			while read -r guard _; do
				case "$guard" in '' | '#'*) continue ;; esac
				add_seed "$guard" test
			done <"$GUARDS_FILE"
			break
			;;
		esac
	done
fi

[ "$((${#SEED_DIRS[@]} + ${#TEST_SEED_DIRS[@]} + ${#KIT_IMPORTS[@]}))" -gt 0 ] || exit 0

if [ "$SEEDS_ONLY" = true ]; then
	printf '%s\n' "${!SEED_DIRS[@]}" "${!TEST_SEED_DIRS[@]}" | sort -u
	exit 0
fi

TEST_ONLY=()
if [ "${#TEST_SEED_DIRS[@]}" -gt 0 ]; then
	mapfile -t TEST_ONLY < <(go list -e -f '{{.ImportPath}}' "${!TEST_SEED_DIRS[@]}")
fi
if [ "${#SEED_DIRS[@]}" -eq 0 ] && [ "${#KIT_IMPORTS[@]}" -eq 0 ]; then
	printf '%s\n' "${TEST_ONLY[@]}" | sort -u
	exit 0
fi

CHANGED_IMPORT_PATHS=("${!KIT_IMPORTS[@]}")
if [ "${#SEED_DIRS[@]}" -gt 0 ]; then
	mapfile -t root_paths < <(go list -e -f '{{.ImportPath}}' "${!SEED_DIRS[@]}")
	CHANGED_IMPORT_PATHS+=("${root_paths[@]}")
fi

CHANGED_JSON="$(printf '%s\n' "${CHANGED_IMPORT_PATHS[@]}" | jq -R . | jq -s .)"

# The import graph is cached per source state: go.mod, go.sum and the git
# blob ids of every tracked .go file, plus the content hash of each modified
# or untracked one, so a stale graph can never under-select.
# AFFECTED_GRAPH_CACHE=off skips the cache.
graph_json() {
	go list -e -json ./... | jq -c '{ImportPath, Deps, TestImports, XTestImports}'
}

cache_dir="${AFFECTED_GRAPH_CACHE_DIR:-${TMPDIR:-/tmp}/levelrail-affected-graph}"
cache_file=""
if [ "${AFFECTED_GRAPH_CACHE:-on}" != off ]; then
	key="$({
		cat go.mod go.sum 2>/dev/null
		git ls-files -s -- '*.go'
		git ls-files -m -o --exclude-standard -- '*.go' | while IFS= read -r f; do [ -f "$f" ] && git hash-object "$f"; done
		go version
		go env GOOS GOARCH GOFLAGS CGO_ENABLED
	} | shasum | awk '{print $1}')"
	cache_file="$cache_dir/$key.jsonl"
fi

if [ -n "$cache_file" ] && [ -s "$cache_file" ]; then
	GRAPH="$(cat "$cache_file")"
else
	GRAPH="$(graph_json)"
	if [ -n "$cache_file" ] && [ -n "$GRAPH" ]; then
		mkdir -p "$cache_dir"
		printf '%s\n' "$GRAPH" >"$cache_file.$$" && mv "$cache_file.$$" "$cache_file"
		# Keep the newest few graphs only.
		# shellcheck disable=SC2012
		ls -t "$cache_dir"/*.jsonl 2>/dev/null | tail -n +6 | xargs rm -f 2>/dev/null || true
	fi
fi

# Deps is already transitive for the package itself; test imports are
# direct only, so their own Deps are folded in to catch a test that
# imports a helper which imports the changed package.
{
	printf '%s\n' "$GRAPH" | jq -r --argjson changed "$CHANGED_JSON" -s '
	  def arr: if type == "array" then . else [] end;
	  ($changed | map({key: ., value: true}) | from_entries) as $set
	  | (map({key: .ImportPath, value: (.Deps | arr)}) | from_entries) as $deps
	  | map(
	      ((.TestImports | arr) + (.XTestImports | arr)) as $timp
	      | ([.ImportPath] + (.Deps | arr) + $timp + ([$timp[] | $deps[.] // []] | add // [])) as $all
	      | select(any($all[]; $set[.] == true))
	      | .ImportPath)
	  | .[]
	'
	printf '%s\n' "${TEST_ONLY[@]}"
} | sed '/^$/d' | sort -u
