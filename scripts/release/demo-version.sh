#!/usr/bin/env bash
# Reads, bumps and verifies the release pinned in the demo Dockerfile.
# Usage: scripts/release/demo-version.sh current [dockerfile]
#        scripts/release/demo-version.sh bump <tag> [dockerfile]    prints bumped, current or skipped
#        scripts/release/demo-version.sh published <tag> | published-current [dockerfile]
set -euo pipefail

default_file=deploy/demo/Dockerfile
image="${DEMO_IMAGE:-ghcr.io/glincker/levelrail}"

# The pin is an image tag (no v); a v form is accepted for git tags and older pins.
stable() { [[ "$1" =~ ^v?[0-9]+\.[0-9]+\.[0-9]+$ ]]; }

current() {
	local v
	v="$(sed -n 's/^ARG LEVELRAIL_VERSION=//p' "$1")"
	stable "$v" || { echo "demo-version: no single stable LEVELRAIL_VERSION in $1" >&2; return 1; }
	echo "${v#v}"
}

# Never moves backwards, so a backfill of an old tag leaves the demo alone.
bump() {
	local tag="$1" file="$2" old tmp
	if ! stable "$tag"; then
		echo skipped
		return 0
	fi
	tag="${tag#v}"
	old="$(current "$file")"
	if [ "$(printf '%s\n%s\n' "$old" "$tag" | sort -V | tail -n 1)" = "$old" ]; then
		echo current
		return 0
	fi
	tmp="$(mktemp)"
	sed "s/^ARG LEVELRAIL_VERSION=.*/ARG LEVELRAIL_VERSION=$tag/" "$file" >"$tmp"
	cat "$tmp" >"$file"
	rm -f "$tmp"
	echo bumped
}

# Anonymous on purpose: the demo build pulls the image without credentials.
published() {
	local ref="$image:${1#v}" tries="${DEMO_IMAGE_RETRIES:-6}" wait="${DEMO_IMAGE_RETRY_SECONDS:-10}" i
	for ((i = 1; i <= tries; i++)); do
		if docker buildx imagetools inspect "$ref" >/dev/null; then
			echo "published: $ref"
			return 0
		fi
		if [ "$i" -lt "$tries" ]; then sleep "$wait"; fi
	done
	echo "demo-version: $ref is not published" >&2
	return 1
}

case "${1:-}" in
current) current "${2:-$default_file}" ;;
bump) bump "${2:?tag}" "${3:-$default_file}" ;;
published) published "${2:?tag}" ;;
published-current)
	version="$(current "${2:-$default_file}")"
	published "$version"
	;;
*)
	echo "usage: demo-version.sh current|bump|published|published-current" >&2
	exit 2
	;;
esac
