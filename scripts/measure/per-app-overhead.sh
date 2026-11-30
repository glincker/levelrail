#!/usr/bin/env bash
# Memory cost per idle app: starts N identical tiny containers, snapshots the
# host before and after with host-footprint.sh, prints MB per app and the
# marginal curve. Starts containers, so it refuses to run without --yes.
#
# Usage: scripts/measure/per-app-overhead.sh --yes [flags]
#   --yes             required: confirms that containers may be started here
#   --runtime CMD     docker, podman or nerdctl (default docker)
#   --via MODE        runtime (plain containers, default) or api (apps created
#                     through a Levelrail instance, so its routing cost is
#                     included). UNTESTED against a real instance: check the
#                     first run by hand. The snapshot is of this host, so the
#                     API must be on loopback, and jq is needed.
#   --api-url URL     Levelrail API base URL for --via api (or LEVELRAIL_API_URL)
#   --token-file F    file holding the API token (or env LEVELRAIL_TOKEN)
#   --image REF       image to run (default nginx:alpine)
#   --counts LIST     comma list of app counts, cumulative (default 1,5,10,30)
#   --settle SECONDS  wait after each step before the snapshot (default 60)
#   --label NAME      row label for compare-table.sh (default: the runtime name;
#                     use docker, podman-crun, containerd or k3s for its template)
#   --out DIR         results directory, outside the repo (default ~/measure-results)
# Cleanup always runs, on success, failure or Ctrl-C: containers are found by
# the label levelrail.measure.run=RUN_ID, API apps by the names this run made,
# and the image is removed only if this run pulled it. If an API app cannot be
# deleted the script names it and exits non-zero.
# Output: DIR/per-app-LABEL-TIMESTAMP.tsv, snapshots under DIR/footprints.
# No ports are published, so docker-proxy is not part of the number.

set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=lib.sh
. "$here/lib.sh"

yes=0 runtime=docker via=runtime image="nginx:alpine" counts="1,5,10,30" settle=60
label="" out="$HOME/measure-results" token_file=""
MEASURE_API_URL="${LEVELRAIL_API_URL:-}"
while [ $# -gt 0 ]; do
	case "$1" in
	--yes) yes=1 && shift ;;
	--runtime) runtime="${2:-}" && shift 2 ;;
	--via) via="${2:-}" && shift 2 ;;
	--api-url) MEASURE_API_URL="${2:-}" && shift 2 ;;
	--token-file) token_file="${2:-}" && shift 2 ;;
	--image) image="${2:-}" && shift 2 ;;
	--counts) counts="${2:-}" && shift 2 ;;
	--settle) settle="${2:-}" && shift 2 ;;
	--label) label="${2:-}" && shift 2 ;;
	--out) out="${2:-}" && shift 2 ;;
	-h | --help) measure_usage "$0" && exit 0 ;;
	*) measure_die "unknown argument: $1 (see --help)" ;;
	esac
done

[ "$yes" -eq 1 ] || measure_die "this starts containers on this host: re-run with --yes"
case "$runtime" in
docker | podman | nerdctl) ;;
*) measure_die "--runtime must be docker, podman or nerdctl" ;;
esac
case "$via" in
runtime) command -v "$runtime" >/dev/null 2>&1 || measure_die "$runtime not found in PATH" ;;
api)
	[ -n "$MEASURE_API_URL" ] || measure_die "--via api needs --api-url or LEVELRAIL_API_URL"
	measure_check_api_url "$MEASURE_API_URL" local
	command -v jq >/dev/null 2>&1 || measure_die "jq not found in PATH"
	measure_load_token "$token_file"
	;;
*) measure_die "--via must be runtime or api" ;;
esac
measure_is_uint "$settle" || measure_die "--settle must be a number of seconds"
settle="$(measure_norm_uint "$settle")"
[ -n "$label" ] || label="$runtime"
measure_safe_label "$label"

count_list="$(printf '%s\n' "$counts" | tr ',' '\n' | sort -n -u)"
for n in $count_list; do
	measure_is_uint "$n" && [ "$n" -gt 0 ] || measure_die "--counts must be positive integers: '$n'"
done
[ -n "$count_list" ] || measure_die "--counts is empty"
count_list="$(for n in $count_list; do measure_norm_uint "$n"; done | sort -n -u)"

out="$(measure_out_dir "$out" "$here")"
run_id="m$(date +%s)x$$"
key="levelrail.measure.run"
work="$(mktemp -d)"
starts="$work/starts"
created="$work/created"
: >"$starts"
: >"$created"
pulled=0 leftover=""

cleanup() {
	local ids name
	if [ "$via" = runtime ]; then
		ids="$("$runtime" ps -aq --filter "label=$key=$run_id" 2>/dev/null || true)"
		if [ -n "$ids" ]; then
			# shellcheck disable=SC2086
			"$runtime" rm -f $ids >/dev/null 2>&1 || measure_log "could not remove some containers: $runtime ps -a --filter label=$key=$run_id"
		fi
		[ "$pulled" -eq 0 ] || "$runtime" rmi "$image" >/dev/null 2>&1 || true
	else
		while read -r name; do
			[ -n "$name" ] || continue
			measure_api DELETE "/api/v1/apps/$name" >/dev/null 2>&1 || leftover="$leftover $name"
		done <"$created"
	fi
	rm -rf "$work"
	if [ -n "$leftover" ]; then
		measure_log "cleanup FAILED, these apps still exist and must be deleted by hand:$leftover"
		exit 1
	fi
}
trap cleanup EXIT
trap 'exit 130' INT TERM

start_one() {
	local name="lrm-$run_id-$1" t0 t1
	if [ "$via" = runtime ]; then
		t0="$(measure_now_ms)"
		"$runtime" run -d --label "$key=$run_id" --name "$name" "$image" >/dev/null
		t1="$(measure_now_ms)"
		echo "$((t1 - t0))" >>"$starts"
	else
		echo "$name" >>"$created"
		measure_api POST /api/v1/apps "$(jq -cn --arg name "$name" --arg image "$image" '{name: $name, image: $image}')" >/dev/null
	fi
}

snap() { "$here/host-footprint.sh" --label "$label-n$1" --out "$out/footprints" --quiet; }
host_kb() { awk -F'\t' '$4 == "host" && $5 == "mem_used_kb" { print $7 }' "$1"; }
helper_kb() { awk -F'\t' '$4 == "helper" { s += $7 } END { print s + 0 }' "$1"; }

if [ "$via" = runtime ] && ! "$runtime" image inspect "$image" >/dev/null 2>&1; then
	# Pull before the baseline so image download never counts as app memory.
	measure_log "pulling $image"
	"$runtime" pull "$image" >/dev/null
	pulled=1
fi

tsv="$out/per-app-$label-$(measure_stamp).tsv"
printf '# measure:per-app v1\n' >"$tsv"
printf 'label\truntime\tvia\timage\tn\thost_used_kb\tdelta_kb\tper_app_mb\tmarginal_mb\thelper_kb\thelper_per_app_mb\tstart_ms_median\n' >>"$tsv"

measure_log "baseline snapshot ($label, run $run_id)"
# Printed up front because a kill -9 or a reboot skips the cleanup trap.
[ "$via" != runtime ] || measure_log "if this run is killed, clean up with: $runtime rm -f \$($runtime ps -aq --filter label=$key=$run_id)"
f="$(snap 0)"
base_used="$(host_kb "$f")"
base_helper="$(helper_kb "$f")"
printf '%s\t%s\t%s\t%s\t0\t%s\t0\tNA\tNA\t%s\tNA\tNA\n' "$label" "$runtime" "$via" "$image" "$base_used" "$base_helper" >>"$tsv"

have=0 prev_n=0 prev_used="$base_used"
for n in $count_list; do
	measure_log "starting apps up to $n"
	while [ "$have" -lt "$n" ]; do
		have=$((have + 1))
		start_one "$have"
	done
	# Waited on in the background so a TERM runs the cleanup at once.
	sleep "$settle" &
	wait $!
	if [ "$via" = runtime ]; then
		running="$("$runtime" ps -q --filter "label=$key=$run_id" | wc -l | tr -d ' ')"
		[ "$running" -eq "$n" ] || measure_log "warning: $running of $n containers are running, the row for n=$n is not steady state"
	fi
	f="$(snap "$n")"
	used="$(host_kb "$f")"
	helper="$(helper_kb "$f")"
	start_med="$(measure_stats <"$starts" | awk '{ print $2 }')"
	awk -v l="$label" -v r="$runtime" -v v="$via" -v i="$image" -v n="$n" -v used="$used" -v base="$base_used" \
		-v pu="$prev_used" -v pn="$prev_n" -v h="$helper" -v bh="$base_helper" -v sm="$start_med" 'BEGIN {
			OFS = "\t"
			print l, r, v, i, n, used, used - base, sprintf("%.2f", (used - base) / n / 1024), \
				sprintf("%.2f", (used - pu) / (n - pn) / 1024), h, sprintf("%.2f", (h - bh) / n / 1024), sm
		}' >>"$tsv"
	prev_n="$n" prev_used="$used"
done

echo "per-app overhead: $label ($runtime via $via, image $image, settle ${settle}s)"
echo "  idle host used: $(measure_kb_to_mb "$base_used") MB"
awk -F'\t' 'NR > 2 && $5 > 0 {
	printf "  n=%-4s host +%.1f MB  per app %s MB  marginal %s MB  helper per app %s MB  start median %s ms\n", $5, $7 / 1024, $8, $9, $11, $12
}' "$tsv"
echo "tsv: $tsv"
