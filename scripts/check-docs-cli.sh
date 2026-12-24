#!/usr/bin/env bash
# Fails when a CLI command, or a command shown in the docs, does not answer --help.
set -euo pipefail
cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
go build -o "$tmp/levelrail-cli" ./cmd/levelrail-cli
go run ./scripts/check-docs-cli -bin "$tmp/levelrail-cli" "$@"
