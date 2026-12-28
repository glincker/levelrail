#!/usr/bin/env bash
# Proves that recent published releases can upgrade themselves to the candidate
# build: each old binary is booted, seeded over its own API, upgraded with its own
# self-upgrade (backup check on) from a local mirror, checked, then rolled back.
#
# Usage: scripts/check-upgrade-from-releases.sh [--candidate BIN] [--version TAG] [--broken-candidate]
#   --broken-candidate  negative control: serve a candidate that cannot start, the script must fail.
# Env (defaults): UPGRADE_CHECK_COUNT=3, UPGRADE_CHECK_REPO, UPGRADE_CHECK_READY_TIMEOUT=90,
#   UPGRADE_CHECK_EXPIRY_TIMEOUT=240, UPGRADE_CHECK_EXPIRE_SECONDS=20, UPGRADE_CHECK_SWEEP=5s,
#   UPGRADE_CHECK_HEALTH_TIMEOUT=120s, UPGRADE_CHECK_SOAK_SECONDS=5
# Needs: gh (GH_TOKEN), curl, jq, sqlite3, python3, setsid, go unless --candidate is given.
# Runs only on a hosted CI runner or inside a container: it starts real servers.

set -euo pipefail

repo_root="$(cd "$(dirname "$0")/.." && pwd)"
repo="${UPGRADE_CHECK_REPO:-${GITHUB_REPOSITORY:-glincker/levelrail}}"
count="${UPGRADE_CHECK_COUNT:-3}"
ready_timeout="${UPGRADE_CHECK_READY_TIMEOUT:-90}"
expiry_timeout="${UPGRADE_CHECK_EXPIRY_TIMEOUT:-240}"
expire_seconds="${UPGRADE_CHECK_EXPIRE_SECONDS:-20}"
sweep="${UPGRADE_CHECK_SWEEP:-5s}"
health_timeout="${UPGRADE_CHECK_HEALTH_TIMEOUT:-120s}"
soak="${UPGRADE_CHECK_SOAK_SECONDS:-5}"
known_file="$repo_root/scripts/upgrade-known-broken.txt"
# The last release that shipped the backup check bug; the list may never grow past it.
known_ceiling="v2.1.2"

candidate="" cand_version="" broken=0
while [ $# -gt 0 ]; do
	case "$1" in
	--candidate) candidate="$2"; shift 2 ;;
	--version) cand_version="$2"; shift 2 ;;
	--broken-candidate) broken=1; shift ;;
	-h | --help) sed -n 2,14p "$0"; exit 0 ;;
	*) echo "unknown flag $1" >&2; exit 2 ;;
	esac
done

die() { echo "upgrade-check: $*" >&2; exit 2; }
if [ "${RUNNER_ENVIRONMENT:-}" != github-hosted ] && [ ! -f /.dockerenv ] && [ ! -f /run/.containerenv ]; then
	die "refusing to run on a host: use a hosted CI runner or a throwaway linux container"
fi
[ "$(uname -s)" = Linux ] || die "needs linux, release server binaries are linux only"
for tool in gh curl jq sqlite3 python3 setsid sha256sum; do command -v "$tool" >/dev/null 2>&1 || die "missing $tool"; done
case "$(uname -m)" in x86_64) arch=amd64 ;; aarch64 | arm64) arch=arm64 ;; *) die "unsupported arch" ;; esac
asset="levelrail-linux-$arch"

# newer A B: true when tag A is a higher version than tag B.
newer() { [ "$1" != "$2" ] && [ "$(printf '%s\n%s\n' "$1" "$2" | sort -V | tail -n1)" = "$1" ]; }

while read -r tag _; do
	case "$tag" in "" | \#*) continue ;; esac
	if newer "$tag" "$known_ceiling"; then
		die "$tag is listed in $(basename "$known_file"): releases after $known_ceiling must upgrade with the check on"
	fi
done <"$known_file"

is_known_broken() { grep -Eq "^${1//./\\.}[[:space:]]" "$known_file"; }

work="$(mktemp -d "${TMPDIR:-/tmp}/upgrade-check.XXXXXX")"
mirror_pid="" server_pidfile=""
kill_server() {
	local pid i
	[ -n "$server_pidfile" ] && [ -f "$server_pidfile" ] || return 0
	pid="$(cat "$server_pidfile")"
	kill -TERM "$pid" 2>/dev/null || true
	for i in $(seq 1 60); do
		kill -0 "$pid" 2>/dev/null || break
		sleep 0.5
	done
	kill -KILL "$pid" 2>/dev/null || true
}
cleanup() {
	kill_server
	[ -z "$mirror_pid" ] || kill "$mirror_pid" 2>/dev/null || true
}
trap cleanup EXIT

free_port() { python3 -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])'; }

listing="$(gh release list --repo "$repo" --exclude-drafts --exclude-pre-releases --limit 40 --json tagName --jq '.[].tagName' |
	grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | sort -Vr)"
[ -n "$listing" ] || die "no published releases found in $repo"

if [ -z "$cand_version" ]; then
	newest="$(head -n1 <<<"$listing")"
	cand_version="${newest%.*}.$((${newest##*.} + 1))"
fi

sources=()
for tag in $listing; do
	[ "${#sources[@]}" -lt "$count" ] || break
	newer "$cand_version" "$tag" || continue
	gh release view "$tag" --repo "$repo" --json assets --jq '.assets[].name' | grep -qx "$asset" || continue
	sources+=("$tag")
done
[ "${#sources[@]}" -gt 0 ] || die "no release older than $cand_version carries $asset"

if [ -z "$candidate" ]; then
	command -v go >/dev/null 2>&1 || die "missing go (or pass --candidate)"
	candidate="$work/candidate"
	(cd "$repo_root" && CGO_ENABLED=0 go build -ldflags "-X github.com/glincker/levelrail/internal/version.Version=$cand_version" -o "$candidate" ./cmd/levelrail)
fi
mirror="$work/mirror/$cand_version"
mkdir -p "$mirror"
cp "$candidate" "$mirror/$asset"
chmod +x "$mirror/$asset"
(cd "$mirror" && sha256sum "$asset" >checksums.txt)

mirror_port="$(free_port)"
python3 -m http.server "$mirror_port" --bind 127.0.0.1 --directory "$work/mirror" >"$work/mirror.log" 2>&1 &
mirror_pid=$!

echo "upgrade-check: candidate $cand_version, upgrading from ${sources[*]}"

wait_ready() {
	local i
	for i in $(seq 1 $((ready_timeout * 2))); do
		curl -fsS -o /dev/null "$base/readyz" 2>/dev/null && return 0
		sleep 0.5
	done
	return 1
}

# api METHOD PATH [JSON]: call the server with the admin session, fail on non-2xx.
api() {
	local out code body=()
	[ $# -lt 3 ] || body=(--data "$3")
	out="$case_dir/api.out"
	code="$(curl -sS -b "$case_dir/jar" -c "$case_dir/jar" -o "$out" -w '%{http_code}' -X "$1" \
		-H 'Content-Type: application/json' "${body[@]}" "$base$2")"
	case "$code" in
	2*) cat "$out" ;;
	*) echo "$1 $2 returned $code: $(head -c 300 "$out")" >&2; return 1 ;;
	esac
}

login() { api POST /api/v1/auth/login "{\"username\":\"admin\",\"password\":\"$password\"}" >/dev/null; }

db() { sqlite3 -cmd '.timeout 5000' "$case_dir/data/levelrail.db" "$1"; }

# fingerprint: the seeded facts that must survive an upgrade and a rollback.
fingerprint() {
	api GET /api/v1/apps/upg-web | jq -cS '{name, image, port, domains}' &&
		api GET /api/v1/apps/upg-expired | jq -cS '{name, image, port}' &&
		db "SELECT 'users', COUNT(*) FROM users;" &&
		db "SELECT app_name, expires_at, stopped_at FROM app_expiry ORDER BY app_name;"
}

set_verify() {
	api PUT /api/v1/settings/runtime/upgrade.verify_backup "{\"value\":$1,\"confirm_weakening\":true}" >/dev/null &&
		[ "$(api GET /api/v1/settings/runtime/upgrade.verify_backup | jq -r '.value | tostring')" = "$1" ]
}

upgrade() { # log
	local acks
	acks="$("$exe" self-upgrade --to "$cand_version" --repo "$repo" --base-url "http://127.0.0.1:$mirror_port" \
		--verify off --dry-run --json 2>/dev/null | jq -r '[.breaking[]?.id] | join(",")' 2>/dev/null || true)"
	"$exe" self-upgrade --to "$cand_version" --repo "$repo" --base-url "http://127.0.0.1:$mirror_port" \
		--verify off --yes --skip-notes-check --ack "$acks" --timeout "$health_timeout" \
		--stop-cmd "$case_dir/stop.sh" --start-cmd "$case_dir/start.sh" --health-url "$base" >"$1" 2>&1
}

installed_version() { "$exe" version --json | tail -n1 | jq -r .version; }

# run_case TAG: any failed step returns 1 with the reason in $reason.
run_case() {
	local tag="$1" dl now before after expires plan restore=() backup stopped="" i
	case_dir="$work/case-$tag"
	mkdir -p "$case_dir/bin" "$case_dir/data" "$case_dir/dl"
	dl="$case_dir/dl"
	reason="download or checksum of $tag failed"
	gh release download "$tag" --repo "$repo" --dir "$dl" --pattern "$asset" --pattern checksums.txt || return 1
	(cd "$dl" && grep " $asset\$" checksums.txt | sha256sum -c - >/dev/null) || return 1
	exe="$case_dir/bin/levelrail"
	install -m 0755 "$dl/$asset" "$exe"

	base="http://127.0.0.1:$(free_port)"
	password="Upg-$(python3 -c 'import secrets; print(secrets.token_hex(12))')"
	server_pidfile="$case_dir/server.pid"
	cat >"$case_dir/env.sh" <<EOF
export APP_DATA_DIR="$case_dir/data"
export APP_HTTP_ADDR="${base#http://}"
export APP_AGENT_ADDR="127.0.0.1:$(free_port)"
export APP_INGRESS_HTTP_ADDR="127.0.0.1:0"
export APP_INGRESS_HTTPS_ADDR="127.0.0.1:0"
export APP_BRAND_FILE="$repo_root/brand.yaml"
export APP_PREVIEW_SWEEP_INTERVAL="$sweep"
export APP_UPGRADE_SOAK_SECONDS="$soak"
export LEVELRAIL_INSECURE_MIRROR=1
unset INVOCATION_ID
EOF
	cat >"$case_dir/stop.sh" <<EOF
#!/usr/bin/env bash
[ -f "$server_pidfile" ] || exit 0
pid="\$(cat "$server_pidfile")"
kill -TERM "\$pid" 2>/dev/null
for i in \$(seq 1 60); do kill -0 "\$pid" 2>/dev/null || exit 0; sleep 0.5; done
kill -KILL "\$pid" 2>/dev/null
exit 0
EOF
	cat >"$case_dir/start.sh" <<EOF
#!/usr/bin/env bash
"$case_dir/stop.sh"
. "$case_dir/env.sh"
APP_ADMIN_USERNAME=admin APP_ADMIN_PASSWORD="\$UPGRADE_CHECK_PASSWORD" setsid nohup "$exe" >>"$case_dir/server.log" 2>&1 </dev/null &
echo \$! >"$server_pidfile"
EOF
	chmod +x "$case_dir/stop.sh" "$case_dir/start.sh"
	export UPGRADE_CHECK_PASSWORD="$password"
	# The upgrade command reads the same settings as the service it replaces.
	# shellcheck disable=SC1091
	. "$case_dir/env.sh"

	reason="old release did not become ready"
	"$case_dir/start.sh" && wait_ready || return 1
	reason="seeding through the old API failed"
	login || return 1
	api POST /api/v1/apps '{"name":"upg-web","image":"nginx:alpine","port":80,"domains":["upg.localhost"]}' >/dev/null || return 1
	api POST /api/v1/apps '{"name":"upg-expired","image":"nginx:alpine","port":80}' >/dev/null || return 1
	now="$(date -u +%s)"
	expires="$(date -u -d "@$((now + expire_seconds))" +%Y-%m-%dT%H:%M:%SZ)"
	api PUT /api/v1/apps/upg-expired/expiry "{\"expires_at\":\"$expires\"}" >/dev/null || return 1
	reason="the expiry never stopped the app within ${expiry_timeout}s"
	for i in $(seq 1 "$expiry_timeout"); do
		stopped="$(db "SELECT stopped_at FROM app_expiry WHERE app_name='upg-expired';")"
		[ -z "$stopped" ] || break
		sleep 1
	done
	[ -n "$stopped" ] || return 1

	reason="could not turn the backup check on"
	set_verify true || return 1
	reason="could not read the seeded data"
	before="$(fingerprint)" || return 1

	if is_known_broken "$tag"; then
		reason="$tag is listed as broken but did not fail the backup check"
		if upgrade "$case_dir/upgrade-blocked.log"; then return 1; fi
		grep -q "did not restore cleanly" "$case_dir/upgrade-blocked.log" || return 1
		reason="$tag did not stay healthy after the refused upgrade"
		wait_ready && [ "$(installed_version)" = "$tag" ] || return 1
		reason="workaround: could not turn the backup check off"
		login && set_verify false || return 1
	fi

	reason="self-upgrade failed"
	upgrade "$case_dir/upgrade.log" || return 1
	reason="the new release is not the installed, ready version"
	wait_ready && [ "$(installed_version)" = "$cand_version" ] || return 1
	reason="data changed across the upgrade"
	login || return 1
	after="$(fingerprint)" || return 1
	[ "$before" = "$after" ] || { diff <(echo "$before") <(echo "$after") >&2 || true; return 1; }
	reason="could not turn the backup check back on"
	set_verify true || return 1

	reason="rollback planning failed"
	plan="$("$exe" rollback --to "$tag" --dry-run --json | tail -n1)" || return 1
	if [ "$(jq -r .restore_required <<<"$plan")" = true ]; then
		backup="$(jq -r '[.backups[]? | select(.compatible)] | sort_by(.created_at) | last | .name // empty' <<<"$plan")"
		reason="rollback needs a database restore and no compatible backup exists"
		[ -n "$backup" ] || return 1
		restore=(--restore-backup "$backup" --confirm-data-loss "$backup")
	fi
	reason="rollback failed"
	"$exe" rollback --to "$tag" --confirm "$tag" "${restore[@]}" --stop-cmd "$case_dir/stop.sh" \
		--start-cmd "$case_dir/start.sh" --health-url "$base" >"$case_dir/rollback.log" 2>&1 || return 1
	reason="the old release is not healthy with intact data after rollback"
	wait_ready && [ "$(installed_version)" = "$tag" ] && login || return 1
	after="$(fingerprint)" || return 1
	[ "$before" = "$after" ] || { diff <(echo "$before") <(echo "$after") >&2 || true; return 1; }
	reason=""
}

failed=0
for tag in "${sources[@]}"; do
	echo "== $tag -> $cand_version"
	if [ "$broken" = 1 ]; then
		# Passes the version probe and the migration dry run, then cannot serve.
		schema_dir="$work/schema"
		mkdir -p "$schema_dir"
		gh release download "$tag" --repo "$repo" --dir "$schema_dir" --pattern "$asset" --clobber
		chmod +x "$schema_dir/$asset"
		schema="$(APP_DATA_DIR="$schema_dir" "$schema_dir/$asset" version --json | tail -n1 | jq -r .schema_version)"
		cat >"$mirror/$asset" <<EOF
#!/bin/sh
# markers the upgrade looks for: version [--json], migrate-check --db
case "\$1" in
version) echo '{"version":"$cand_version","schema_version":$schema}' ;;
migrate-check) echo '{"schema_before":$schema,"schema_after":$schema}' ;;
*) echo "deliberately broken candidate" >&2; exit 1 ;;
esac
EOF
		(cd "$mirror" && sha256sum "$asset" >checksums.txt)
	fi
	reason=""
	if run_case "$tag"; then
		echo "PASS $tag -> $cand_version"
	else
		failed=1
		echo "UPGRADE FAILED $tag -> $cand_version: $reason"
		for log in "$case_dir"/upgrade*.log "$case_dir/rollback.log" "$case_dir/server.log"; do
			[ -f "$log" ] || continue
			echo "--- $(basename "$log")"
			# The first boot log can carry a setup token; keep it out of CI output.
			grep -viE 'token|password' "$log" | tail -n 30 || true
		done
	fi
	kill_server
done

exit "$failed"
