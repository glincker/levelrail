#!/usr/bin/env bash
# Fails when docs/public/openapi.json breaks clients of the last release tag.
# Intentional breaks go in scripts/openapi-breaking-allow.txt as "<finding> | <reason>".
set -euo pipefail
repo_root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$repo_root"
tag="$(git describe --tags --abbrev=0 --match 'v*' 2>/dev/null || true)"
if [ -z "$tag" ]; then
	echo "check-openapi-breaking: no release tag found, nothing to compare"
	exit 0
fi
old="$(mktemp)"
trap 'rm -f "$old"' EXIT
if ! git show "$tag:docs/public/openapi.json" >"$old" 2>/dev/null; then
	echo "check-openapi-breaking: $tag has no docs/public/openapi.json, nothing to compare"
	exit 0
fi
echo "check-openapi-breaking: comparing against $tag"
go run ./scripts/check-openapi-breaking "$old" docs/public/openapi.json scripts/openapi-breaking-allow.txt
