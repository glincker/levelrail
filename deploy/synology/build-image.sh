#!/usr/bin/env bash
# Builds the agent image from the current commit into a tar for Container Manager.
# Usage: deploy/synology/build-image.sh [output.tar]
# Env: PLATFORM (default linux/amd64), IMAGE (default levelrail-agent:nas),
# BUILDER (buildx builder, default is the current one).
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
root=$(git -C "$here" rev-parse --show-toplevel)
out=${1:-levelrail-agent-nas.tar}
platform=${PLATFORM:-linux/amd64}
image=${IMAGE:-levelrail-agent:nas}

src=$(mktemp -d)
trap 'rm -rf "$src"' EXIT
# Committed files only, so local edits and env files never reach the image.
git -C "$root" archive HEAD | tar -x -C "$src"

version=$(git -C "$root" describe --tags --always)
docker buildx build ${BUILDER:+--builder "$BUILDER"} \
  --platform "$platform" \
  --build-arg "VERSION=$version" \
  --provenance=false \
  -f "$here/Dockerfile" \
  -t "$image" \
  --load \
  "$src"
docker save -o "$out" "$image"
echo "wrote $out ($image, $platform, $version)"
