#!/usr/bin/env bash
# Whole-host memory and process table snapshot, as TSV plus a short summary.
# Read-only: it starts nothing and changes nothing on the host.
#
# Usage: scripts/measure/host-footprint.sh --label NAME [flags]
#   --label NAME   tag for this snapshot (letters, digits, . _ -), required
#   --out DIR      results directory, outside the repo (default ~/measure-results)
#   --top N        how many top RSS processes to record (default 15)
#   --watch LIST   comma list of process names to total; a trailing * matches a
#                  prefix (default levelrail,levelrail-agent,dockerd,containerd,
#                  containerd-shim*,conmon,podman,k3s*,kubelet,buildkitd,docker-proxy);
#                  Linux cuts process names to 15 characters, so match on that
#   --units LIST   comma list of systemd units whose cgroup memory.current is read
#                  (default levelrail,levelrail-agent,docker,containerd,podman,k3s)
#   --quiet        print only the TSV path
# Env (host settings, used by the self test):
#   MEASURE_PROC_ROOT    procfs root (default /proc)
#   MEASURE_CGROUP_ROOT  cgroup v2 root (default /sys/fs/cgroup)
# Output: DIR/footprint-LABEL-TIMESTAMP.tsv with columns
#   ts label host kind name count kb pss_kb
# kind is host, proc (watched name totals), helper (one row per shim or conmon,
# count holds the pid), cgroup or top. Linux gives real numbers; macOS falls
# back to vm_stat and has no PSS or cgroup rows. PSS needs root to read
# smaps_rollup of other users' processes and is NA otherwise.

set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=lib.sh
. "$here/lib.sh"

label="" out="$HOME/measure-results" top=15 quiet=0
watch="levelrail,levelrail-agent,dockerd,containerd,containerd-shim*,conmon,podman,k3s*,kubelet,buildkitd,docker-proxy"
units="levelrail,levelrail-agent,docker,containerd,podman,k3s"
while [ $# -gt 0 ]; do
	case "$1" in
	--label) label="${2:-}" && shift 2 ;;
	--out) out="${2:-}" && shift 2 ;;
	--top) top="${2:-}" && shift 2 ;;
	--watch) watch="${2:-}" && shift 2 ;;
	--units) units="${2:-}" && shift 2 ;;
	--quiet) quiet=1 && shift ;;
	-h | --help) measure_usage "$0" && exit 0 ;;
	*) measure_die "unknown argument: $1 (see --help)" ;;
	esac
done
measure_safe_label "$label"
measure_is_uint "$top" || measure_die "--top must be a number"

proc_root="${MEASURE_PROC_ROOT:-/proc}"
cg_root="${MEASURE_CGROUP_ROOT:-/sys/fs/cgroup}"
out="$(measure_out_dir "$out" "$here")"
ts="$(measure_stamp)"
host="$(hostname 2>/dev/null | tr -c 'A-Za-z0-9._\n-' '_')"
tsv="$out/footprint-$label-$ts.tsv"
ps_file="$(mktemp)"
trap 'rm -f "$ps_file"' EXIT

row() { printf '%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n' "$ts" "$label" "$host" "$@" >>"$tsv"; }

printf '# measure:footprint v1\n' >"$tsv"
printf 'ts\tlabel\thost\tkind\tname\tcount\tkb\tpss_kb\n' >>"$tsv"

if [ -r "$proc_root/meminfo" ]; then
	while read -r name kb; do
		row host "$name" 1 "$kb" NA
	done < <(awk '
		{ sub(":", "", $1); m[$1] = $2 }
		END {
			print "mem_total_kb", m["MemTotal"] + 0
			print "mem_available_kb", m["MemAvailable"] + 0
			print "mem_used_kb", m["MemTotal"] - m["MemAvailable"]
			print "swap_used_kb", m["SwapTotal"] - m["SwapFree"]
			print "shmem_kb", m["Shmem"] + 0
		}' "$proc_root/meminfo")
elif command -v vm_stat >/dev/null 2>&1; then
	page="$(sysctl -n hw.pagesize)"
	total_kb="$(($(sysctl -n hw.memsize) / 1024))"
	used_kb="$(vm_stat | awk -v page="$page" '
		/^Pages active/ { a = $3 + 0 }
		/^Pages wired down/ { w = $4 + 0 }
		/occupied by compressor/ { c = $5 + 0 }
		END { printf "%d\n", (a + w + c) * page / 1024 }')"
	row host mem_total_kb 1 "$total_kb" NA
	row host mem_available_kb 1 "$((total_kb - used_kb))" NA
	row host mem_used_kb 1 "$used_kb" NA
else
	measure_die "no $proc_root/meminfo and no vm_stat: cannot read host memory"
fi

ps -e -o pid= -o rss= -o comm= >"$ps_file" 2>/dev/null || measure_die "ps failed"

awk -v watch="$watch" -v proc="$proc_root" -v pre="$ts	$label	$host" '
	function readpss(pid,    f, line, a, s, ok) {
		f = proc "/" pid "/smaps_rollup"
		s = 0
		ok = 0
		while ((getline line < f) > 0) {
			if (line ~ /^Pss:/) {
				split(line, a, " ")
				s += a[2]
				ok = 1
			}
		}
		close(f)
		return ok ? s : -1
	}
	BEGIN {
		OFS = "\t"
		n = split(watch, W, ",")
		for (i = 1; i <= n; i++) {
			shown[i] = W[i]
			prefix[i] = 0
			if (W[i] ~ /\*$/) {
				prefix[i] = 1
				sub(/\*$/, "", W[i])
			}
			pssok[i] = 1
		}
	}
	{
		pid = $1
		rss = $2
		c = $0
		sub(/^[ \t]*[0-9]+[ \t]+[0-9]+[ \t]+/, "", c)
		sub(/.*\//, "", c)
		gsub(/[ \t]+/, "_", c)
		if (c == "") next
		for (i = 1; i <= n; i++) {
			if ((prefix[i] && index(c, W[i]) == 1) || (!prefix[i] && c == W[i])) {
				p = readpss(pid)
				cnt[i]++
				rsum[i] += rss
				if (p < 0) pssok[i] = 0
				else psum[i] += p
				if (c ~ /^containerd-shim/ || c == "conmon")
					print pre, "helper", c, pid, rss, (p < 0 ? "NA" : p)
				break
			}
		}
	}
	END {
		for (i = 1; i <= n; i++)
			print pre, "proc", shown[i], cnt[i] + 0, rsum[i] + 0, (cnt[i] > 0 && pssok[i] ? psum[i] : "NA")
	}' "$ps_file" >>"$tsv"

if [ -r "$cg_root/cgroup.controllers" ]; then
	IFS=',' read -r -a unit_list <<<"$units"
	for unit in "${unit_list[@]}"; do
		f="$cg_root/system.slice/$unit.service/memory.current"
		[ -r "$f" ] || continue
		row cgroup "$unit.service" 1 "$(($(cat "$f") / 1024))" NA
	done
fi

sort -k2,2nr "$ps_file" | head -n "$top" | awk -v pre="$ts	$label	$host" '
	BEGIN { OFS = "\t" }
	{
		pid = $1
		rss = $2
		c = $0
		sub(/^[ \t]*[0-9]+[ \t]+[0-9]+[ \t]+/, "", c)
		sub(/.*\//, "", c)
		gsub(/[ \t]+/, "_", c)
		print pre, "top", c, pid, rss, "NA"
	}' >>"$tsv"

if [ "$quiet" -eq 1 ]; then
	echo "$tsv"
	exit 0
fi

awk -F'\t' -v label="$label" -v ts="$ts" '
	function mb(kb) { return sprintf("%.1f MB", kb / 1024) }
	NR <= 2 { next }
	$4 == "host" { hostv[$5] = $7 }
	$4 == "proc" && $6 > 0 { procs = procs sprintf("  %-18s x%-3d rss %-10s pss %s\n", $5, $6, mb($7), ($8 == "NA" ? "NA" : mb($8))) }
	$4 == "helper" { hn++; hkb += $7 }
	$4 == "cgroup" { cgs = cgs sprintf("  %-26s %s\n", $5, mb($7)) }
	$4 == "top" { tops = tops sprintf("  %-26s pid %-7s %s\n", $5, $6, mb($7)) }
	END {
		printf "host footprint: %s at %s\n", label, ts
		printf "  used %s of %s (available %s)\n", mb(hostv["mem_used_kb"]), mb(hostv["mem_total_kb"]), mb(hostv["mem_available_kb"])
		if (procs != "") printf "watched processes:\n%s", procs
		if (hn > 0) printf "per-container helpers: %d, rss %s, %s each\n", hn, mb(hkb), mb(hkb / hn)
		if (cgs != "") printf "cgroup memory.current (includes page cache):\n%s", cgs
		printf "top by rss:\n%s", tops
	}' "$tsv"
echo "tsv: $tsv"
