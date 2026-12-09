#!/usr/bin/env bash
# Prints the space separated image tags for a release; the first is the primary.
# Usage: scripts/release/image-tags.sh <release-tag> <is-main-push: true|false> [registry]
# Every registry gets the same set, without the git tag's v; the third argument is ignored.
set -euo pipefail

tag="${1:?release tag}"
is_main="${2:-false}"

if [ "$is_main" = "true" ]; then
	echo "edge"
elif [[ "$tag" =~ ^v([0-9]+\.[0-9]+\.[0-9]+-[0-9A-Za-z.-]+)$ ]]; then
	echo "${BASH_REMATCH[1]} beta"
elif [[ "$tag" =~ ^v([0-9]+\.[0-9]+\.[0-9]+)$ ]]; then
	echo "${BASH_REMATCH[1]} latest"
else
	echo "image-tags: not a release tag: $tag" >&2
	exit 1
fi
