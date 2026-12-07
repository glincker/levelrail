#!/usr/bin/env bash
# Prints the space separated image tags for a release; the first is the primary.
# Usage: scripts/release/image-tags.sh <release-tag> <is-main-push: true|false> [hub]
# GHCR also keeps the exact vX.Y.Z that installs pull; "hub" lists the shorter Docker Hub set.
set -euo pipefail

tag="${1:?release tag}"
is_main="${2:-false}"
registry="${3:-ghcr}"

if [ "$is_main" = "true" ]; then
	echo "edge"
elif [[ "$tag" == *-* ]]; then
	[ "$registry" = "hub" ] && tag="${tag#v}"
	echo "$tag beta"
elif [[ "$tag" =~ ^v([0-9]+)\.([0-9]+)\.([0-9]+)$ ]]; then
	major="${BASH_REMATCH[1]}"
	minor="${BASH_REMATCH[2]}"
	patch="${BASH_REMATCH[3]}"
	short="${major}.${minor}.${patch} ${major}.${minor} ${major} latest"
	if [ "$registry" = "hub" ]; then
		echo "$short"
	else
		echo "$tag $short"
	fi
else
	echo "image-tags: not a release tag: $tag" >&2
	exit 1
fi
