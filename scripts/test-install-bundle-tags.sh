#!/bin/sh
# Checks that install.sh refuses a bad image tar before any image is loaded.
# It extracts the two tag functions from install.sh, so no root or docker is needed.
set -eu
here="$(cd "$(dirname "$0")/.." && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

fatal() { printf 'FATAL: %s\n' "$*" >&2; exit 1; }
sed -n '/^bundle_check_tags() {/,/^}/p;/^bundle_check_all_tags() {/,/^}/p' "$here/install.sh" >"$work/fns.sh"
[ -s "$work/fns.sh" ] || { echo "tag functions not found in install.sh" >&2; exit 1; }

mk_tar() { # name tag
	d="$work/$1.d"
	mkdir -p "$d"
	printf '[{"Config":"c","RepoTags":["%s"],"Layers":[]}]' "$2" >"$d/manifest.json"
	tar -cf "$work/$1.tar" -C "$d" manifest.json
}
mk_tar good redis:7
mk_tar bad evil:latest
# a ./manifest.json twin next to manifest.json must be refused
d="$work/twin.d"; mkdir -p "$d"
printf '[{"Config":"c","RepoTags":["redis:7"],"Layers":[]}]' >"$d/manifest.json"
tar -cf "$work/twin.tar" -C "$d" manifest.json
tar -rf "$work/twin.tar" -C "$d" ./manifest.json

BUNDLE_DIR="$work"
export BUNDLE_DIR
rows="redis:7 amd64 sha256:a good.tar
mongo:7 amd64 sha256:b bad.tar"
if (
	. "$work/fns.sh"
	bundle_check_all_tags "$rows" amd64
) 2>"$work/err"; then
	echo "FAIL: a mismatched tag was accepted" >&2
	exit 1
fi
grep -q "would tag a name other than mongo:7" "$work/err" || { echo "FAIL: wrong refusal text" >&2; cat "$work/err" >&2; exit 1; }
echo "ok: tag check refuses before any load"

if (
	. "$work/fns.sh"
	bundle_check_tags "$work/twin.tar" redis:7
) 2>"$work/err2"; then
	echo "FAIL: a ./manifest.json twin was accepted" >&2
	exit 1
fi
grep -q "ambiguous manifest.json" "$work/err2" || { echo "FAIL: wrong twin refusal" >&2; cat "$work/err2" >&2; exit 1; }
echo "ok: manifest.json twin refused"
