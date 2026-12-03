#!/bin/bash
# Builds levelrail-cli from this commit as the external binary the macOS bundle ships.
# Prints the version stamped into it.
set -euo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
triple=${1:-$(rustc -vV | sed -n 's/^host: //p')}
case $triple in
  aarch64-apple-darwin) goarch=arm64 ;;
  x86_64-apple-darwin) goarch=amd64 ;;
  *)
    printf 'error: no bundled CLI for target %s\n' "$triple" >&2
    exit 1
    ;;
esac

# Setup downloads the control plane of this version, so it has to be a release tag.
version=${APP_RELEASE_VERSION:-v$(sed -n 's/^ *"\.": *"\([0-9.]*\)".*/\1/p' "$root/.github/release-please/.release-please-manifest.json")}
[[ $version =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || {
  printf 'error: not a release version: %s\n' "$version" >&2
  exit 1
}

out=$root/desktop/src-tauri/binaries/levelrail-cli-$triple
(cd "$root" && CGO_ENABLED=0 GOOS=darwin GOARCH=$goarch go build \
  -ldflags "-s -w -X github.com/glincker/levelrail/internal/version.Version=$version" \
  -o "$out" ./cmd/levelrail-cli)
printf '%s\n' "$version"
