#!/usr/bin/env bash
# Runs a CI Go test lane through gotestsum: bounded reruns of failed tests,
# JUnit/JSON output, merged coverage across reruns, quarantine handling, and
# a job summary naming every test that passed only on retry.
#
# Usage: scripts/ci-go-test.sh <lane-name> <package>...
#
# Environment:
#   GO_TEST_FLAGS       extra go test flags (e.g. "-short -timeout=13m")
#   GO_TEST_GCFLAGS     passed to -gcflags as one argument (optional)
#   COVERPROFILE        write a merged coverage profile here (optional)
#   RERUNS              reruns per failed test (default 2 on the docker lane, 0 elsewhere)
#   RERUN_MAX_FAILURES  skip reruns entirely above this many failures (default 5)
#   SHARD               "i/n": run shard i of n, packed by scripts/ci-test-weights.txt (single package only)
#   TEST_NAME_FILTER    "|"-joined regex: shard only tests matching this,
#                       from scripts/ci-go-plan.sh's internal/api narrowing
#   TEST_NAME_SKIP     "|"-joined top-level test names to leave out of this
#                       lane (a sibling lane runs them alone)
#   QUARANTINE          "skip" (default) skips .github/flaky-tests.txt entries,
#                       "only" runs just those entries
#   RESULTS_DIR         output directory (default test-results)
set -uo pipefail

lane="${1:?usage: ci-go-test.sh <lane-name> <package>...}"
shift
[ "$#" -gt 0 ] || {
	echo "ci-go-test.sh: no packages given" >&2
	exit 2
}
packages=("$@")

root="$(git rev-parse --show-toplevel)"
cd "$root" || exit 2

case "$lane" in
docker) default_reruns=2 ;;
*) default_reruns=0 ;;
esac
reruns="${RERUNS:-$default_reruns}"
max_failures="${RERUN_MAX_FAILURES:-5}"
quarantine_mode="${QUARANTINE:-skip}"
out="${RESULTS_DIR:-test-results}/$lane"
mkdir -p "$out"
: >"$out/flaky.txt"
: >"$out/failed.txt"

read -r -a flags <<<"${GO_TEST_FLAGS:-}"
# Its own variable because a value like "pkg=-N -l" holds a space.
if [ -n "${GO_TEST_GCFLAGS:-}" ]; then
	flags+=("-gcflags=$GO_TEST_GCFLAGS")
fi
summary="${GITHUB_STEP_SUMMARY:-/dev/null}"

pkg_paths="$(go list "${packages[@]}")" || exit 2

quarantined=()
quarantined_pkgs=()
if [ -f .github/flaky-tests.txt ]; then
	while read -r qpkg qtest _; do
		case "$qpkg" in '' | '#'*) continue ;; esac
		if grep -qxF "$qpkg" <<<"$pkg_paths"; then
			quarantined+=("$qtest")
			quarantined_pkgs+=("$qpkg")
		fi
	done <.github/flaky-tests.txt
fi
quarantine_re=""
if [ "${#quarantined[@]}" -gt 0 ]; then
	quarantine_re="^($(
		IFS='|'
		echo "${quarantined[*]}"
	))\$"
fi

case "$quarantine_mode" in
skip)
	skip_names=""
	if [ "${#quarantined[@]}" -gt 0 ]; then
		skip_names="$(
			IFS='|'
			echo "${quarantined[*]}"
		)"
	fi
	if [ -n "${TEST_NAME_SKIP:-}" ]; then
		skip_names="${skip_names:+$skip_names|}$TEST_NAME_SKIP"
	fi
	[ -n "$skip_names" ] && flags+=("-skip=^($skip_names)\$")
	;;
only)
	if [ -z "$quarantine_re" ]; then
		echo "No quarantined tests in lane $lane." | tee -a "$summary"
		exit 0
	fi
	flags+=("-run=$quarantine_re")
	mapfile -t packages < <(printf '%s\n' "${quarantined_pkgs[@]}" | sort -u)
	;;
*)
	echo "ci-go-test.sh: QUARANTINE must be skip or only" >&2
	exit 2
	;;
esac

if [ -n "${SHARD:-}" ]; then
	if [ "${#packages[@]}" -ne 1 ]; then
		echo "ci-go-test.sh: SHARD needs exactly one package" >&2
		exit 2
	fi
	shard_i="${SHARD%/*}"
	shard_n="${SHARD#*/}"
	# Same build flags as the run below, so the package compiles once per job.
	# Vet is off: the Lint job runs govet.
	list_flags=(-vet=off)
	for f in "${flags[@]}"; do
		case "$f" in -race | -tags=* | -gcflags=*) list_flags+=("$f") ;; esac
	done
	[ -n "${COVERPROFILE:-}" ] && list_flags+=(-cover -covermode=set)
	flags+=("-vet=off")
	names="$(go test -list '.*' "${list_flags[@]}" "${packages[0]}" | grep -E '^(Test|Example|Fuzz)' | sort)" || exit 2
	if [ -n "${TEST_NAME_FILTER:-}" ]; then
		# Shard within the narrowed set, not every test in the package:
		# an empty shard below just means this lane found nothing to do.
		names="$(grep -E "^($TEST_NAME_FILTER)\$" <<<"$names" || true)"
	fi
	shard_names="$(scripts/ci-shard-names.sh "$shard_i" "$shard_n" scripts/ci-test-weights.txt <<<"$names" | paste -sd'|' -)"
	if [ -z "$shard_names" ]; then
		echo "Shard $SHARD of $lane has no tests." | tee -a "$summary"
		exit 0
	fi
	flags+=("-run=^($shard_names)\$")
fi

covdir=""
trailing=()
if [ -n "${COVERPROFILE:-}" ]; then
	# Raw coverage data accumulates across reruns; -coverprofile would be
	# overwritten by each rerun's partial profile.
	covdir="$(mktemp -d)"
	flags+=("-cover" "-covermode=set")
	trailing=("-args" "-test.gocoverdir=$covdir")
fi

gotestsum_args=(
	--format pkgname-and-test-fails
	--jsonfile "$out/events.json"
	--junitfile "$out/junit.xml"
	--packages "${packages[*]}"
)
if [ "$reruns" -gt 0 ]; then
	gotestsum_args+=(
		--rerun-fails="$reruns"
		--rerun-fails-max-failures="$max_failures"
		--rerun-fails-report "$out/reruns.txt"
		--rerun-fails-abort-on-data-race
	)
fi

gotestsum "${gotestsum_args[@]}" -- "${flags[@]}" "${trailing[@]}"
status=$?

if [ -n "$covdir" ]; then
	if go tool covdata textfmt -i="$covdir" -o "$COVERPROFILE"; then
		# A lane whose packages all lack test files leaves covdir empty;
		# covdata textfmt then exits 0 but writes a 0-byte file, no
		# "mode: set" header for the notest append below to land after.
		[ -s "$COVERPROFILE" ] || echo "mode: set" >"$COVERPROFILE"
		# Packages without test files never run a binary, so they leave no
		# raw data; plain -coverprofile still reports them at 0%.
		notest="$(go list -f '{{if and (not .TestGoFiles) (not .XTestGoFiles)}}{{.ImportPath}}{{end}}' "${packages[@]}")"
		if [ -n "$notest" ]; then
			tmp="$(mktemp)"
			# shellcheck disable=SC2086 # one import path per word
			go test -coverprofile="$tmp" $notest >/dev/null && tail -n +2 "$tmp" >>"$COVERPROFILE"
			rm -f "$tmp"
		fi
	else
		echo "ci-go-test.sh: no coverage data recorded" >&2
		[ "$status" -eq 0 ] && status=1
	fi
	rm -rf "$covdir"
fi

# A test that both failed and passed is flaky; one that only failed is broken.
# Parents of a flaky subtest are dropped so each flake is listed once.
jq -rs '
	[.[] | select(.Test != null and (.Action == "pass" or .Action == "fail"))]
	| group_by([.Package, .Test])
	| map({pkg: .[0].Package, test: .[0].Test,
	       pass: map(select(.Action == "pass")) | length,
	       fail: map(select(.Action == "fail")) | length})
	| map(select(.fail > 0)) as $f
	| $f[]
	| . as $t
	| select([$f[] | select(.pkg == $t.pkg and (.test | startswith($t.test + "/")))] | length == 0)
	| "\(if .pass > 0 then "flaky" else "failed" end) \(.pkg) \(.test) \(.fail) \(.pass + .fail)"
' "$out/events.json" 2>/dev/null | while read -r kind pkg test fails runs; do
	echo "$pkg $test $fails/$runs" >>"$out/$kind.txt"
done

{
	echo "### Go tests: $lane"
	if [ -s "$out/flaky.txt" ]; then
		echo
		echo "Passed only on retry (flaky, see .github/CONTRIBUTING.md#flaky-tests):"
		echo
		echo "| Package | Test | Failed / total attempts |"
		echo "| --- | --- | --- |"
		awk '{printf "| `%s` | `%s` | %s |\n", $1, $2, $3}' "$out/flaky.txt"
	fi
	if [ -s "$out/failed.txt" ]; then
		echo
		echo "Failed on every attempt:"
		echo
		awk '{printf "- `%s` `%s`\n", $1, $2}' "$out/failed.txt"
	fi
	if [ ! -s "$out/flaky.txt" ] && [ ! -s "$out/failed.txt" ]; then
		echo
		echo "Every test passed on its first attempt."
	fi
} >>"$summary"

while read -r pkg test attempts; do
	echo "::warning title=Flaky test::$pkg $test failed $attempts attempts and passed the rest"
done <"$out/flaky.txt"

exit "$status"
