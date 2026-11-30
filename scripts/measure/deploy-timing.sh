#!/usr/bin/env bash
# Time from the deploy API call to the first HTTP 200 on the app URL, repeated
# K times, with the server's own per-phase durations when it reports them.
# Triggers real deploys of an existing app, so it refuses to run without --yes.
#
# Usage: scripts/measure/deploy-timing.sh --yes --app NAME --url URL [flags]
#        scripts/measure/deploy-timing.sh --compare A.tsv,B.tsv
#   --yes            required: confirms that deploys may be triggered
#   --api-url URL    Levelrail API base URL (or env LEVELRAIL_API_URL); https, or
#                    http on loopback only, because the token travels with it
#   --token-file F   file holding the API token (or env LEVELRAIL_TOKEN)
#   --app NAME       existing app to redeploy
#   --url URL        app URL polled for the first 200
#   --image REF      image the app runs now (default: read from the API)
#   --image-b REF    second image whose response body differs from --image; runs
#                    then alternate B, A, B and first_200 is the first 200 whose
#                    body differs from the one served just before the deploy
#   --expect REGEX   a 200 only counts when its body matches
#   --runs K         repetitions (default 5)
#   --poll-ms MS     client poll interval (default 100)
#   --timeout S      give up on one run after S seconds (default 300)
#   --pause S        wait between runs (default 5)
#   --insecure       accept an untrusted certificate on --url (staging certs)
#   --label NAME     tag for the gate settings in force (default default)
#   --out DIR        results directory, outside the repo (default ~/measure-results)
#   --compare LIST   print min, median, max per label and metric from result files
# Comparing gate settings: this script never changes settings. Read and change
# them yourself, run once per setting with a different --label, then --compare:
#   levelrail-cli settings runtime list | grep '^deploy\.'
#   levelrail-cli settings runtime get deploy.stable_window
#   levelrail-cli settings runtime set deploy.stable_window VALUE
#   levelrail-cli settings runtime reset deploy.stable_window
# (deploy.watch_window, deploy.previous_release_hold and deploy.drain_timeout
# are read and changed the same way.)
# Metrics: first_200 is client side, resolution one poll interval plus a round
# trip; api_done is client side, resolution five poll intervals; phase:NAME
# rows are the server's duration_ms from GET /api/v1/deployments/ID/phases.
# first_200 is checked per run: when the previous release already answers 200
# before the deploy, the run only counts with --image-b (the body must change);
# otherwise that run records NA and api_done and phases carry the result.
# Timestamps need bash 5 or GNU date for millisecond cost; older bash forks perl.
# Output: DIR/deploy-timing-LABEL-TIMESTAMP.tsv (label run deploy_id metric ms).

set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=lib.sh
. "$here/lib.sh"

yes=0 app="" url="" image="" image_b="" expect="" runs=5 poll_ms=100 timeout=300 pause=5 insecure=0
label="default" out="$HOME/measure-results" token_file="" compare=""
MEASURE_API_URL="${LEVELRAIL_API_URL:-}"
while [ $# -gt 0 ]; do
	case "$1" in
	--yes) yes=1 && shift ;;
	--api-url) MEASURE_API_URL="${2:-}" && shift 2 ;;
	--token-file) token_file="${2:-}" && shift 2 ;;
	--app) app="${2:-}" && shift 2 ;;
	--url) url="${2:-}" && shift 2 ;;
	--image) image="${2:-}" && shift 2 ;;
	--image-b) image_b="${2:-}" && shift 2 ;;
	--expect) expect="${2:-}" && shift 2 ;;
	--runs) runs="${2:-}" && shift 2 ;;
	--poll-ms) poll_ms="${2:-}" && shift 2 ;;
	--timeout) timeout="${2:-}" && shift 2 ;;
	--pause) pause="${2:-}" && shift 2 ;;
	--insecure) insecure=1 && shift ;;
	--label) label="${2:-}" && shift 2 ;;
	--out) out="${2:-}" && shift 2 ;;
	--compare) compare="${2:-}" && shift 2 ;;
	-h | --help) measure_usage "$0" && exit 0 ;;
	*) measure_die "unknown argument: $1 (see --help)" ;;
	esac
done

# summarize FILE...: one line per label and metric with min, median, max.
summarize() {
	printf '%-14s %-22s %8s %8s %8s %4s\n' label metric min_ms median_ms max_ms n
	awk -F'\t' 'FNR > 2 && $5 ~ /^[0-9]+$/ { print $1 "\t" $4 "\t" $5 }' "$@" |
		sort -t "$(printf '\t')" -k1,1 -k2,2 -k3,3n |
		awk -F'\t' '
			function flush() {
				if (n > 0) printf "%-14s %-22s %8d %8d %8d %4d\n", l, m, v[1], v[int((n + 1) / 2)], v[n], n
				n = 0
			}
			$1 != l || $2 != m { flush(); l = $1; m = $2 }
			{ v[++n] = $3 }
			END { flush() }'
}

if [ -n "$compare" ]; then
	IFS=',' read -r -a files <<<"$compare"
	for f in "${files[@]}"; do
		[ -r "$f" ] || measure_die "cannot read $f"
	done
	summarize "${files[@]}"
	exit 0
fi

[ "$yes" -eq 1 ] || measure_die "this triggers real deploys of the app: re-run with --yes"
for tool in curl jq; do
	command -v "$tool" >/dev/null 2>&1 || measure_die "$tool not found in PATH"
done
[ -n "$MEASURE_API_URL" ] || measure_die "--api-url or LEVELRAIL_API_URL is required"
measure_check_api_url "$MEASURE_API_URL"
[ -n "$app" ] || measure_die "--app is required"
[ -n "$url" ] || measure_die "--url is required"
for v in "$runs" "$poll_ms" "$timeout" "$pause"; do
	measure_is_uint "$v" || measure_die "--runs, --poll-ms, --timeout and --pause must be numbers"
done
runs="$(measure_norm_uint "$runs")" poll_ms="$(measure_norm_uint "$poll_ms")"
timeout="$(measure_norm_uint "$timeout")" pause="$(measure_norm_uint "$pause")"
[ "$runs" -gt 0 ] || measure_die "--runs must be at least 1"
measure_safe_label "$label"
measure_load_token "$token_file"
out="$(measure_out_dir "$out" "$here")"

site_opts=(-sS --max-time 2)
[ "$insecure" -eq 0 ] || site_opts+=(-k)
site_code="" site_body=""

site_probe() {
	local resp
	resp="$(curl "${site_opts[@]}" -w '\n%{http_code}' "$url" 2>/dev/null || true)"
	site_code="$(printf '%s\n' "$resp" | tail -n 1)"
	site_body="$(printf '%s\n' "$resp" | sed '$d')"
}

# True when the last probe was a 200 (and matched --expect when given).
site_serving() {
	[ "$site_code" = 200 ] || return 1
	[ -z "$expect" ] || printf '%s\n' "$site_body" | grep -Eq -- "$expect"
}

if [ -z "$image" ]; then
	image="$(measure_api GET "/api/v1/apps/$app" | jq -r '.image // empty')"
	[ -n "$image" ] || measure_die "app $app has no image to redeploy: pass --image"
fi

tsv="$out/deploy-timing-$label-$(measure_stamp).tsv"
printf '# measure:deploy-timing v1\n' >"$tsv"
printf 'label\trun\tdeploy_id\tmetric\tms\n' >>"$tsv"
sleep_s="$(awk -v ms="$poll_ms" 'BEGIN { printf "%.3f\n", ms / 1000 }')"

run=0 warned=0
while [ "$run" -lt "$runs" ]; do
	run=$((run + 1))
	target="$image"
	[ -z "$image_b" ] || [ $((run % 2)) -eq 0 ] || target="$image_b"
	body="$(jq -cn --arg image "$target" '{image: $image}')"

	# The previous release keeps answering during a deploy, so a 200 proves
	# nothing unless the app was down before or its body is seen to change.
	t200="" before="" mode=first
	site_probe
	if site_serving; then
		if [ -n "$image_b" ]; then
			mode=changed before="$site_body"
		else
			mode=skip t200=NA
			[ "$warned" -eq 1 ] || measure_log "$url already answers 200 before the deploy: first_200 is NA for such runs (pass --image-b to time it)"
			warned=1
		fi
	fi

	t0="$(measure_now_ms)"
	resp="$(measure_api POST "/api/v1/apps/$app/deploys" "$body")"
	id="$(printf '%s' "$resp" | jq -r '.deploy_id // empty')"
	if [ -z "$id" ]; then
		measure_log "run $run: no deploy_id in the response (pending approval, or queued for an offline node): cannot be timed"
		summarize "$tsv"
		echo "tsv: $tsv"
		exit 2
	fi
	deadline=$((t0 + timeout * 1000))
	tdone="" phases="" tick=0 after=0
	while [ -z "$t200" ] || [ -z "$tdone" ]; do
		now="$(measure_now_ms)"
		[ "$now" -lt "$deadline" ] || break
		if [ -z "$t200" ]; then
			site_probe
			if site_serving && { [ "$mode" = first ] || [ "$site_body" != "$before" ]; }; then
				t200=$(($(measure_now_ms) - t0))
			elif [ -n "$tdone" ]; then
				after=$((after + 1))
				if [ "$after" -gt 20 ]; then
					measure_log "run $run: the body never changed after the deploy finished, --image and --image-b must serve different bodies"
					t200=NA
				fi
			fi
		fi
		# The API is asked every fifth tick so status polling does not load the control plane being measured.
		if [ -z "$tdone" ] && [ $((tick % 5)) -eq 0 ]; then
			phases="$(measure_api GET "/api/v1/deployments/$id/phases" 2>/dev/null || true)"
			if [ -n "$phases" ] && [ "$(printf '%s' "$phases" | jq -r '.finished_at // empty' 2>/dev/null)" != "" ]; then
				tdone=$(($(measure_now_ms) - t0))
			fi
		fi
		tick=$((tick + 1))
		sleep "$sleep_s"
	done
	printf '%s\t%s\t%s\tfirst_200\t%s\n' "$label" "$run" "$id" "${t200:-timeout}" >>"$tsv"
	printf '%s\t%s\t%s\tapi_done\t%s\n' "$label" "$run" "$id" "${tdone:-timeout}" >>"$tsv"
	if [ -n "$tdone" ]; then
		printf '%s' "$phases" | jq -r --arg l "$label" --arg r "$run" --arg id "$id" \
			'.phases[]? | select(.duration_ms != null) | [$l, $r, $id, "phase:" + .phase, (.duration_ms | tostring)] | @tsv' >>"$tsv"
		status="$(printf '%s' "$phases" | jq -r '.status // "unknown"')"
	else
		status="timeout"
	fi
	measure_log "run $run/$runs deploy $id ($target): first_200=${t200:-timeout} ms, api_done=${tdone:-timeout} ms, status $status"
	[ "$run" -eq "$runs" ] || sleep "$pause"
done

echo "deploy timing: app $app, label $label, $runs runs, poll ${poll_ms} ms"
summarize "$tsv"
echo "tsv: $tsv"
