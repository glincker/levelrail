#!/usr/bin/env bash
# Shared helpers for scripts/measure. Sourced by the other scripts, never run.

measure_log() { printf '[measure] %s\n' "$*" >&2; }

measure_die() {
	printf 'error: %s\n' "$*" >&2
	exit 2
}

# Prints the leading comment block of the calling script as its help text.
measure_usage() { sed -n '2,/^$/p' "$1" | sed 's/^# \{0,1\}//'; }

measure_stamp() { date -u +%Y%m%dT%H%M%SZ; }

measure_now_ms() {
	local t
	if [ -n "${EPOCHREALTIME:-}" ]; then
		t="${EPOCHREALTIME/[.,]/}"
		echo "${t%???}"
		return
	fi
	# BSD date has no %N and prints a literal letter, so fall back to perl.
	t="$(date +%s%N 2>/dev/null || true)"
	case "$t" in
	"" | *[!0-9]*) perl -MTime::HiRes=time -e 'printf "%d\n", time()*1000' 2>/dev/null || echo "$(($(date +%s) * 1000))" ;;
	*) echo "$((t / 1000000))" ;;
	esac
}

measure_safe_label() {
	case "$1" in
	"" | *[!A-Za-z0-9._-]*) measure_die "label must be non-empty and use only letters, digits, dot, underscore, hyphen: '$1'" ;;
	esac
}

measure_is_uint() {
	case "$1" in
	"" | *[!0-9]*) return 1 ;;
	esac
}

# Creates the results directory and prints its real path. Raw numbers are
# unverified until reviewed, so they must not land inside the repo checkout.
measure_out_dir() {
	local dir="$1" here="$2" probe="$1" real root
	[ -n "$dir" ] || measure_die "--out needs a directory"
	# Checked on the nearest existing parent so a refusal creates nothing.
	while [ ! -d "$probe" ]; do probe="$(dirname "$probe")"; done
	real="$(cd "$probe" && pwd -P)"
	root="$(cd "$here/../.." && pwd -P)"
	case "$real/" in
	"$root"/*) measure_die "refusing to write results inside the repo ($real): pass --out with a path outside it" ;;
	esac
	mkdir -p "$dir" || measure_die "cannot create $dir"
	# Checked again on the real path: a ".." after a missing part can lead back in.
	real="$(cd "$dir" && pwd -P)"
	case "$real/" in
	"$root"/*) measure_die "refusing to write results inside the repo ($real): pass --out with a path outside it" ;;
	esac
	echo "$real"
}

# Strips leading zeros so bash arithmetic does not read the value as octal.
measure_norm_uint() { echo "$((10#$1))"; }

# measure_check_api_url URL [local]: the bearer token goes to this URL, so
# plain http is allowed on loopback only; "local" demands loopback outright.
measure_check_api_url() {
	local url="$1" need_local="${2:-}" host
	host="${url#*://}"
	host="${host%%/*}"
	case "$host" in
	"["*)
		host="${host#[}"
		host="${host%%]*}"
		;;
	*) host="${host%%:*}" ;;
	esac
	case "$host" in
	127.0.0.1 | localhost | ::1) return 0 ;;
	esac
	[ -z "$need_local" ] || measure_die "this mode measures the local host, so the API must be on loopback, not $host"
	case "$url" in
	https://*) ;;
	*) measure_die "refusing to send the API token over plain http to $host: use https or a loopback address" ;;
	esac
}

# Reads integers on stdin, prints "min median max n" (median of an even count
# is the lower middle value, so every printed number was really observed).
measure_stats() {
	sort -n | awk 'NF { v[++n] = $1 }
		END { if (n == 0) { print "NA NA NA 0"; exit } print v[1], v[int((n + 1) / 2)], v[n], n }'
}

measure_kb_to_mb() { awk -v kb="$1" 'BEGIN { printf "%.1f\n", kb / 1024 }'; }

# Token comes from a file or the environment, never from argv, so it does
# not show up in the process table this harness itself records.
measure_load_token() {
	local file="$1"
	if [ -n "$file" ]; then
		[ -r "$file" ] || measure_die "cannot read token file $file"
		MEASURE_TOKEN="$(tr -d '[:space:]' <"$file")"
	else
		MEASURE_TOKEN="${LEVELRAIL_TOKEN:-}"
	fi
	[ -n "$MEASURE_TOKEN" ] || measure_die "no API token: set LEVELRAIL_TOKEN or pass --token-file"
}

# measure_api METHOD PATH [JSON_BODY]: prints the response body, fails on HTTP errors.
measure_api() {
	local method="$1" path="$2" body="${3:-}"
	local args=(-fsS --max-time 30 -X "$method" -K -)
	[ -z "$body" ] || args+=(-H 'Content-Type: application/json' --data "$body")
	printf 'header = "Authorization: Bearer %s"\n' "$MEASURE_TOKEN" | curl "${args[@]}" "${MEASURE_API_URL%/}$path"
}
