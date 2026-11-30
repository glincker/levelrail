#!/usr/bin/env bash
# Self test for scripts/measure: syntax, --help, refusals, and one full pass of
# each script against fake docker, ps and curl commands placed first in PATH,
# with fixture procfs and cgroup trees. Starts no container, calls no host.
#
# Usage: scripts/measure/selftest.sh

set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
case "${1:-}" in
-h | --help) sed -n '2,/^$/p' "$0" | sed 's/^# \{0,1\}//' && exit 0 ;;
esac

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
bin="$tmp/bin" out="$tmp/out" state="$tmp/state"
mkdir -p "$bin" "$state" "$tmp/proc/101" "$tmp/cg/system.slice/docker.service"
fails=0

pass() { printf 'ok    %s\n' "$1"; }
fail() {
	printf 'FAIL  %s\n' "$1"
	fails=$((fails + 1))
}
check() { # NAME CMD...: passes when the command succeeds
	local name="$1"
	shift
	if "$@" >/dev/null 2>&1; then pass "$name"; else fail "$name"; fi
}
refuses() { # NAME CMD...: passes when the command fails
	local name="$1"
	shift
	if "$@" >/dev/null 2>&1; then fail "$name"; else pass "$name"; fi
}

# 8 GiB host with 2 GiB available; the fake docker lowers MemAvailable by
# 4096 kB per container, so the expected per-app cost is exactly 4.00 MB.
write_meminfo() {
	local n
	n="$(wc -l <"$state/containers" | tr -d ' ')"
	printf 'MemTotal: 8388608 kB\nMemAvailable: %s kB\nSwapTotal: 0 kB\nSwapFree: 0 kB\nShmem: 1024 kB\n' \
		"$((2097152 - n * 4096))" >"$tmp/proc/meminfo"
}
: >"$state/containers"
: >"$state/docker.log"
echo "nginx:a" >"$state/image"
write_meminfo
printf 'Rss: 50000 kB\nPss: 40000 kB\n' >"$tmp/proc/101/smaps_rollup"
echo "cpu memory" >"$tmp/cg/cgroup.controllers"
echo 104857600 >"$tmp/cg/system.slice/docker.service/memory.current"

cat >"$bin/docker" <<EOF
#!/usr/bin/env bash
echo "\$*" >>"$state/docker.log"
case "\$1" in
image) exit 0 ;;
run)
	echo "c\$(wc -l <"$state/containers" | tr -d ' ')" >>"$state/containers"
	n="\$(wc -l <"$state/containers" | tr -d ' ')"
	printf 'MemTotal: 8388608 kB\nMemAvailable: %s kB\nSwapTotal: 0 kB\nSwapFree: 0 kB\nShmem: 1024 kB\n' "\$((2097152 - n * 4096))" >"$tmp/proc/meminfo"
	echo "c\$n"
	;;
ps) cat "$state/containers" ;;
rm) : >"$state/containers" ;;
esac
EOF

cat >"$bin/ps" <<EOF
#!/usr/bin/env bash
printf '  101  50000 /usr/bin/dockerd\n  102  30000 containerd\n  103  90000 levelrail\n  104  20000 levelrail-agent\n  105 200000 /opt/some app/big proc\n'
i=0
while read -r _; do
	i=\$((i + 1))
	printf ' %s  3072 containerd-shim\n' "\$((2000 + i))"
done <"$state/containers"
EOF

cat >"$bin/curl" <<EOF
#!/usr/bin/env bash
echo "\$*" >>"$state/curl.log"
case " \$* " in *" -K "*) cat >/dev/null ;; esac
case "\$*" in
*/phases*) echo '{"status":"succeeded","finished_at":"2026-01-01T00:00:02Z","phases":[{"phase":"pull","duration_ms":120},{"phase":"health","duration_ms":900},{"phase":"queued","duration_ms":null}]}' ;;
*/deploys*)
	printf '%s' "\$*" | sed -n 's/.*"image":"\([^"]*\)".*/\1/p' >"$state/image"
	echo '{"name":"demo","deploy_id":"dep-1"}'
	;;
*/api/v1/apps/*) echo '{"name":"demo","image":"nginx:a"}' ;;
*) printf 'hello from %s\n200' "\$(cat "$state/image")" ;;
esac
EOF
chmod +x "$bin/docker" "$bin/ps" "$bin/curl"

export PATH="$bin:$PATH"
export MEASURE_PROC_ROOT="$tmp/proc" MEASURE_CGROUP_ROOT="$tmp/cg"
unset LEVELRAIL_API_URL LEVELRAIL_TOKEN

scripts="lib.sh host-footprint.sh per-app-overhead.sh deploy-timing.sh install-timing.sh compare-table.sh selftest.sh"
for s in $scripts; do
	check "syntax $s" bash -n "$here/$s"
	[ "$s" = lib.sh ] && continue
	if "$here/$s" --help 2>/dev/null | grep -q '^Usage:'; then pass "help $s"; else fail "help $s"; fi
done

# host-footprint
refuses "footprint needs a label" "$here/host-footprint.sh" --out "$out"
refuses "footprint refuses a results dir inside the repo" "$here/host-footprint.sh" --label x --out "$here/selftest-out"
check "a refused results dir is not created" test ! -e "$here/selftest-out"
fp="$("$here/host-footprint.sh" --label idle --out "$out" --quiet)"
check "footprint used memory is total minus available" grep -q "host	mem_used_kb	1	6291456	NA" "$fp"
check "footprint totals dockerd with PSS" grep -q "proc	dockerd	1	50000	40000" "$fp"
check "footprint keeps agent apart from control plane" grep -q "proc	levelrail-agent	1	20000	NA" "$fp"
check "footprint reads cgroup memory" grep -q "cgroup	docker.service	1	102400	NA" "$fp"
check "footprint top row survives spaces in a path" grep -q "top	big_proc	105	200000" "$fp"
check "footprint summary prints" "$here/host-footprint.sh" --label human --out "$out"

# per-app-overhead
refuses "per-app refuses without --yes" "$here/per-app-overhead.sh" --counts 1 --settle 0 --out "$out"
check "per-app started nothing when refused" test ! -s "$state/docker.log"
pa_out="$("$here/per-app-overhead.sh" --yes --runtime docker --counts 1,3 --settle 0 --out "$out" 2>/dev/null)"
pa="$(printf '%s\n' "$pa_out" | sed -n 's/^tsv: //p')"
# shellcheck disable=SC2016
check "per-app n=3 costs 4.00 MB per app" awk -F'\t' '$5 == 3 && $8 == "4.00" && $9 == "4.00" { ok = 1 } END { exit !ok }' "$pa"
# shellcheck disable=SC2016
check "per-app helper cost is 3.00 MB per app" awk -F'\t' '$5 == 3 && $11 == "3.00" { ok = 1 } END { exit !ok }' "$pa"
check "per-app labels its containers" grep -q -- "run -d --label levelrail.measure.run=" "$state/docker.log"
check "per-app cleanup removed by label" grep -q "^rm -f c" "$state/docker.log"
check "per-app left no container behind" test ! -s "$state/containers"
: >"$state/docker.log"
refuses "per-app api mode refuses a remote API" env LEVELRAIL_TOKEN=x "$here/per-app-overhead.sh" --yes --via api --api-url https://api.invalid --counts 1 --settle 0 --out "$out"
refuses "per-app fails on a broken count list" "$here/per-app-overhead.sh" --yes --counts 1,x --settle 0 --out "$out"

# deploy-timing
refuses "deploy-timing refuses without --yes" "$here/deploy-timing.sh" --api-url https://api.invalid --app demo --url http://app.invalid --out "$out"
refuses "deploy-timing needs a token" "$here/deploy-timing.sh" --yes --api-url https://api.invalid --app demo --url http://app.invalid --out "$out"
echo "selftest-token" >"$tmp/token"
refuses "deploy-timing refuses plain http to a remote API" "$here/deploy-timing.sh" --yes --api-url http://api.invalid \
	--token-file "$tmp/token" --app demo --url http://app.invalid --runs 1 --out "$out"
check "deploy-timing sent nothing when refused" test ! -e "$state/curl.log"
# The app already answers 200 here, as it does on every run after the first.
same_out="$("$here/deploy-timing.sh" --yes --api-url https://api.invalid --token-file "$tmp/token" --app demo \
	--url http://app.invalid --expect 'hello' --runs 3 --poll-ms 10 --pause 0 --timeout 030 --label same --out "$out" 2>/dev/null)"
same="$(printf '%s\n' "$same_out" | sed -n 's/^tsv: //p')"
check "deploy-timing does not time the previous release" test "$(grep -c "	first_200	[0-9]" "$same")" -eq 0
check "deploy-timing still records api_done for those runs" test "$(grep -c "	api_done	[0-9]" "$same")" -eq 3
dt_out="$("$here/deploy-timing.sh" --yes --api-url https://api.invalid --token-file "$tmp/token" --app demo \
	--url http://app.invalid --image-b nginx:b --runs 3 --poll-ms 10 --pause 0 --label fast --out "$out" 2>/dev/null)"
dt="$(printf '%s\n' "$dt_out" | sed -n 's/^tsv: //p')"
check "deploy-timing times every run once the body changes" test "$(grep -c "	first_200	[0-9]" "$dt")" -eq 3
check "deploy-timing alternates the two images" test "$(grep -c '"image":"nginx:b"' "$state/curl.log")" -eq 2
check "deploy-timing records server phases" grep -q "fast	1	dep-1	phase:health	900" "$dt"
check "deploy-timing skips phases without a duration" test "$(grep -c "phase:queued" "$dt")" -eq 0
check "deploy-timing keeps the token out of argv" test "$(grep -c "selftest-token" "$state/curl.log")" -eq 0
if "$here/deploy-timing.sh" --compare "$dt" | grep -q "^fast  *phase:health  *900  *900  *900  *3"; then
	pass "deploy-timing compare prints min median max"
else
	fail "deploy-timing compare prints min median max"
fi

# install-timing
refuses "install-timing refuses without the long flag" "$here/install-timing.sh" --out "$out"
printf '1000\t@@start install.sh\n1500\tPreflight checks:\n2500\tDownloading levelrail v1...\n6500\tChecksum verified.\n7000\tWaiting for the control plane to come up...\n9000\tControl plane is healthy.\n9400\tLevelrail v1 installed and running.\n9500\t@@end rc=0\n' >"$tmp/install.log"
it_out="$("$here/install-timing.sh" --parse "$tmp/install.log" --label fixture --out "$out")"
it="$(printf '%s\n' "$it_out" | sed -n 's/^tsv: //p')"
check "install-timing download phase is 4000 ms" grep -q "fixture	fetch_binary	1500	4000" "$it"
check "install-timing health wait is 2000 ms" grep -q "fixture	wait_healthy	6000	2000" "$it"
check "install-timing total is 8500 ms" grep -q "fixture	total	0	8500" "$it"

# compare-table
# Two more runs of the same label: the newest file must not win, the median must.
awk -F'\t' 'BEGIN { OFS = "\t" } NR > 2 && $5 > 0 { $8 = "2.00" } { print }' "$pa" >"$tmp/pa-low.tsv"
awk -F'\t' 'BEGIN { OFS = "\t" } NR > 2 && $5 > 0 { $8 = "9.00" } { print }' "$pa" >"$tmp/pa-high.tsv"
table="$("$here/compare-table.sh" "$pa" "$tmp/pa-low.tsv" "$tmp/pa-high.tsv" "$dt" "$fp")"
check "compare-table shows the median of three runs" grep -q "^| Docker (runc) | 6144.0 (3 runs) | 4.00 at n=3 (3 runs) | 3.00 (3 runs) | " <<<"$table"
check "compare-table marks missing runtimes" grep -q "^| k3s | not measured | not measured " <<<"$table"
check "compare-table adds rows for other labels" grep -q "^| fast | not measured .* | [0-9][0-9]* (3 runs) |$" <<<"$table"
refuses "compare-table rejects a foreign file" "$here/compare-table.sh" "$tmp/install.log"

# No em or en dash in this folder (pattern built from octal so this file stays clean).
dash="$(printf '\342\200\224')|$(printf '\342\200\223')"
refuses "no long dashes in scripts/measure" grep -rqE "$dash" "$here"

if [ "$fails" -gt 0 ]; then
	echo "selftest: $fails check(s) failed"
	exit 1
fi
echo "selftest: all checks passed"
