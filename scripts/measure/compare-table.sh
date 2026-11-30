#!/usr/bin/env bash
# Merges result TSV files from this folder's scripts into one markdown table
# that compares container runtimes. Reads files only, prints to stdout.
#
# Usage: scripts/measure/compare-table.sh FILE.tsv [FILE.tsv ...] > table.md
# Accepted inputs (told apart by their first line):
#   per-app-*.tsv        idle host MB, MB per app and helper MB per app at the
#                        largest N of each file, median container start time
#   footprint-*.tsv      idle host MB for a label that has no per-app file
#                        (for example a k3s host snapshot labelled k3s)
#   deploy-timing-*.tsv  deploy to first 200 (api_done when there is none)
# Rows come from the file labels. The template always shows docker,
# podman-crun, containerd and k3s, and adds any other label it finds. A cell
# with no data says "not measured". Several files with one label are never
# dropped: each cell is the median over all of them (lower middle for an even
# count) followed by how many runs fed it. Record the host, kernel and
# versions in the lines above the table.

set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=lib.sh
. "$here/lib.sh"

case "${1:-}" in
-h | --help) measure_usage "$0" && exit 0 ;;
"") measure_die "no input files (see --help)" ;;
esac

facts="$(mktemp)"
trap 'rm -f "$facts"' EXIT

for f in "$@"; do
	[ -r "$f" ] || measure_die "cannot read $f"
	case "$(head -n 1 "$f")" in
	"# measure:per-app v1")
		awk -F'\t' 'FNR <= 2 { next }
			$5 == 0 { print $1 "\tidle_mb\t" sprintf("%.1f", $6 / 1024) }
			$5 > 0 && $5 >= n { n = $5; l = $1; per = $8; helper = $11; start = $12 }
			END {
				if (n > 0) {
					print l "\tper_app_mb\t" per
					print l "\tper_app_n\t" n
					print l "\thelper_mb\t" helper
					print l "\tstart_ms\t" start
				}
			}' "$f" >>"$facts"
		;;
	"# measure:footprint v1")
		awk -F'\t' 'FNR > 2 && $4 == "host" && $5 == "mem_used_kb" { print $2 "\tidle_fp_mb\t" sprintf("%.1f", $7 / 1024) }' "$f" >>"$facts"
		;;
	"# measure:deploy-timing v1")
		awk -F'\t' 'FNR > 2 && ($4 == "first_200" || $4 == "api_done") { print $1 "\tdeploy_" $4 "\t" $5 }' "$f" >>"$facts"
		;;
	*) measure_die "$f is not a result file from scripts/measure" ;;
	esac
done

# values LABEL KEY: every numeric value recorded for that cell, one per line.
values() { awk -F'\t' -v l="$1" -v k="$2" '$1 == l && $2 == k && $3 ~ /^-?[0-9.]+$/ { print $3 }' "$facts"; }

# agg LABEL KEY [NOTE]: "median (N runs)", or nothing when there is no value.
agg() {
	local stats med n
	stats="$(values "$1" "$2" | measure_stats)"
	med="$(echo "$stats" | awk '{ print $2 }')"
	n="$(echo "$stats" | awk '{ print $4 }')"
	[ "$n" -gt 0 ] || return 0
	if [ "$n" -eq 1 ]; then echo "$med${3:-} (1 run)"; else echo "$med${3:-} ($n runs)"; fi
}

cell() { if [ -n "$1" ]; then echo "$1"; else echo "not measured"; fi; }

display() {
	case "$1" in
	docker) echo "Docker (runc)" ;;
	podman-crun) echo "Podman (crun)" ;;
	containerd) echo "containerd (nerdctl)" ;;
	k3s) echo "k3s" ;;
	*) echo "$1" ;;
	esac
}

template="docker podman-crun containerd k3s"
extra="$(cut -f1 "$facts" | sort -u | grep -v -x -e docker -e podman-crun -e containerd -e k3s || true)"

echo "Runtime comparison, generated $(date -u +%Y-%m-%d)"
echo
echo "Host: (fill in: model, RAM, kernel, storage)  Versions: (fill in per runtime)"
echo
echo "Each cell is the median over all result files for that runtime, with the number of runs behind it."
echo
echo "| Runtime | Idle host MB | Per-app MB | Helper MB per app | Container start ms | Deploy to first 200 ms |"
echo "| --- | --- | --- | --- | --- | --- |"
# shellcheck disable=SC2086
for label in $template $extra; do
	idle="$(agg "$label" idle_mb)"
	[ -n "$idle" ] || idle="$(agg "$label" idle_fp_mb)"
	ns="$(values "$label" per_app_n | sort -n -u | paste -sd/ -)"
	deploy="$(agg "$label" deploy_first_200)"
	[ -n "$deploy" ] || deploy="$(agg "$label" deploy_api_done " api_done")"
	printf '| %s | %s | %s | %s | %s | %s |\n' "$(display "$label")" "$(cell "$idle")" \
		"$(cell "$(agg "$label" per_app_mb " at n=$ns")")" "$(cell "$(agg "$label" helper_mb)")" \
		"$(cell "$(agg "$label" start_ms)")" "$(cell "$deploy")"
done
