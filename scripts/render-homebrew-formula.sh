#!/usr/bin/env bash
# Render the Homebrew formula for a release tag from a release's checksums.txt.
# Usage: scripts/render-homebrew-formula.sh <tag> <checksums.txt> [template] [--allow-placeholder]
# template defaults to levelrail-cli; "levelrail" renders the tap formula named levelrail.
# A formula that still has an @...@ placeholder (the core template's source sha256) is
# refused unless --allow-placeholder is given, so a half-filled formula is never published.
set -euo pipefail

allow_placeholder=0
args=()
for a in "$@"; do
	case "$a" in
	--allow-placeholder) allow_placeholder=1 ;;
	*) args+=("$a") ;;
	esac
done
set -- ${args[@]+"${args[@]}"}

tag="${1:?usage: render-homebrew-formula.sh <tag> <checksums.txt> [template] [--allow-placeholder]}"
sums="${2:?usage: render-homebrew-formula.sh <tag> <checksums.txt> [template] [--allow-placeholder]}"
tmpl="${3:-levelrail-cli}"
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

sha_for() {
	local sum
	sum="$(awk -v f="levelrail-cli-$1" '$2 == f { print $1 }' "$sums")"
	[ -n "$sum" ] || { echo "no checksum for levelrail-cli-$1 in $sums" >&2; exit 1; }
	echo "$sum"
}

darwin_arm64="$(sha_for darwin-arm64)" || exit 1
darwin_amd64="$(sha_for darwin-amd64)" || exit 1
linux_arm64="$(sha_for linux-arm64)" || exit 1
linux_amd64="$(sha_for linux-amd64)" || exit 1

rendered="$(sed \
	-e "s|@TAG@|${tag}|g" \
	-e "s|@VERSION@|${tag#v}|g" \
	-e "s|@SHA_DARWIN_ARM64@|${darwin_arm64}|" \
	-e "s|@SHA_DARWIN_AMD64@|${darwin_amd64}|" \
	-e "s|@SHA_LINUX_ARM64@|${linux_arm64}|" \
	-e "s|@SHA_LINUX_AMD64@|${linux_amd64}|" \
	"$root/deploy/packaging/homebrew/${tmpl}.rb.tmpl")"

if [ "$allow_placeholder" -eq 0 ] && printf '%s\n' "$rendered" | grep -Eq '@[A-Z0-9_]+@'; then
	left="$(printf '%s\n' "$rendered" | grep -Eo '@[A-Z0-9_]+@' | sort -u | tr '\n' ' ')"
	echo "the ${tmpl} formula still has unfilled placeholders (${left}). Fill them, or pass --allow-placeholder to render a template." >&2
	exit 1
fi
printf '%s\n' "$rendered"
