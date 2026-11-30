#!/usr/bin/env bash
# Wall time per installer phase on a throwaway Linux host. It runs install.sh
# unchanged, stamps every output line as it arrives, and maps the installer's
# own progress lines to phases. This really installs the product on the host.
#
# Usage: sudo scripts/measure/install-timing.sh \
#          --i-understand-this-installs-on-this-host [flags] [-- INSTALLER_ARGS]
#        scripts/measure/install-timing.sh --parse STAMPED_LOG [--label NAME]
#   --i-understand-this-installs-on-this-host   required for a real run
#   --installer PATH  installer to run with sh (default: install.sh of this checkout)
#   --label NAME      tag for this run (default install)
#   --out DIR         results directory, outside the repo (default ~/measure-results)
#   --parse FILE      only re-read a stamped log from an earlier run, install nothing
#   -- ARGS           passed to the installer as they are
# The installer prints no timestamps, so a phase starts when its marker line
# arrives and ends at the next marker; lines buffered by the installer shift a
# boundary by that much. Phases: startup, preflight, runtime_install,
# fetch_binary, verify_and_install, wait_healthy, post_health, reachability,
# https, cli_install, summary.
# Output: DIR/install-LABEL-TIMESTAMP.log (epoch ms, tab, line) and
# DIR/install-timing-LABEL-TIMESTAMP.tsv (label phase start_offset_ms duration_ms).

set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=lib.sh
. "$here/lib.sh"

ack=0 installer="$here/../../install.sh" label="install" out="$HOME/measure-results" parse=""
while [ $# -gt 0 ]; do
	case "$1" in
	--i-understand-this-installs-on-this-host) ack=1 && shift ;;
	--installer) installer="${2:-}" && shift 2 ;;
	--label) label="${2:-}" && shift 2 ;;
	--out) out="${2:-}" && shift 2 ;;
	--parse) parse="${2:-}" && shift 2 ;;
	-h | --help) measure_usage "$0" && exit 0 ;;
	--) shift && break ;;
	*) measure_die "unknown argument: $1 (see --help)" ;;
	esac
done
measure_safe_label "$label"

# phases STAMPED_LOG: prints the TSV body, one row per phase plus a total.
phases() {
	awk -F'\t' -v label="$label" '
		function phase_of(l) {
			if (l ~ /^Preflight checks:/) return "preflight"
			if (l ~ /^Installing Docker/) return "runtime_install"
			if (l ~ /^(Downloading |Using local binary )/ || l ~ /is already installed and its checksum matches/) return "fetch_binary"
			if (l ~ /^Checksum verified\./) return "verify_and_install"
			if (l ~ /^Waiting for the control plane/) return "wait_healthy"
			if (l ~ /^Control plane is healthy\./) return "post_health"
			if (l ~ /^Checking that ports 80 and 443/) return "reachability"
			if (l ~ /Enabling HTTPS for /) return "https"
			if (l ~ /^CLI installer checksum verified/) return "cli_install"
			if (l ~ /installed and running\.$/) return "summary"
			return ""
		}
		function close_phase(now) {
			if (cur == "") return
			if (!(cur in first)) { first[cur] = start - t0; order[++n] = cur }
			dur[cur] += now - start
		}
		{
			line = $0
			sub(/^[0-9]+\t/, "", line)
			if (NR == 1) { t0 = $1; cur = "startup"; start = $1 }
			last = $1
			p = phase_of(line)
			if (p != "" && p != cur) { close_phase($1); cur = p; start = $1 }
		}
		END {
			if (NR == 0) exit 1
			close_phase(last)
			OFS = "\t"
			for (i = 1; i <= n; i++) print label, order[i], first[order[i]], dur[order[i]]
			print label, "total", 0, last - t0
		}' "$1"
}

report() {
	local tsv="$1" log="$2"
	printf '# measure:install-timing v1\n' >"$tsv"
	printf 'label\tphase\tstart_offset_ms\tduration_ms\n' >>"$tsv"
	phases "$log" >>"$tsv" || measure_die "no lines in $log"
	echo "install timing: $label"
	awk -F'\t' 'NR > 2 { printf "  %-20s %8.1f s  (starts at %.1f s)\n", $2, $4 / 1000, $3 / 1000 }' "$tsv"
	echo "tsv: $tsv"
}

if [ -n "$parse" ]; then
	[ -r "$parse" ] || measure_die "cannot read $parse"
	out="$(measure_out_dir "$out" "$here")"
	report "$out/install-timing-$label-$(measure_stamp).tsv" "$parse"
	exit 0
fi

[ "$ack" -eq 1 ] || measure_die "this installs the product on THIS host: use a throwaway server and pass --i-understand-this-installs-on-this-host"
[ "$(uname -s)" = Linux ] || measure_die "the installer only supports Linux: run this on the throwaway host itself"
[ "$(id -u)" -eq 0 ] || measure_die "run as root (sudo), the installer needs it"
[ -r "$installer" ] || measure_die "installer not found: $installer"
out="$(measure_out_dir "$out" "$here")"
ts="$(measure_stamp)"
log="$out/install-$label-$ts.log"

printf '%s\t@@start %s\n' "$(measure_now_ms)" "$installer" >"$log"
set +e
sh "$installer" "$@" 2>&1 | while IFS= read -r line; do
	printf '%s\n' "$line"
	printf '%s\t%s\n' "$(measure_now_ms)" "$line" >>"$log"
done
rc="${PIPESTATUS[0]}"
set -e
printf '%s\t@@end rc=%s\n' "$(measure_now_ms)" "$rc" >>"$log"

report "$out/install-timing-$label-$ts.tsv" "$log"
[ "$rc" -eq 0 ] || measure_die "installer exited $rc: the timings above describe a failed run (log: $log)"
