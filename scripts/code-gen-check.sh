#!/usr/bin/env bash
# Runs every checked-in generator and fails if any tracked file changes, so a
# forgotten regeneration is caught in CI. Usage: scripts/code-gen-check.sh
set -uo pipefail
cd "$(git rev-parse --show-toplevel)" || exit 2

snap() { { git status --porcelain; git diff; } | shasum | cut -d' ' -f1; }
before="$(snap)"

fail=0
run() {
	echo "code-gen-check: $*"
	"$@" >/dev/null 2>&1 || { echo "generator failed: $*" >&2; fail=1; }
}

run go run ./scripts/gen-api-reference
run go run ./scripts/gen-go-sdk
run go run ./scripts/gen-python-sdk
run go run ./scripts/gen-sdk-events
run go run ./scripts/gen-runtime-settings-docs
run go run ./scripts/geniacref
run go run ./scripts/gen-field-docs
run scripts/gen-skill-references.sh
# Pure-python SDK tests only when an interpreter exists; -B keeps the tree clean.
if command -v python3 >/dev/null 2>&1; then run python3 -B -m unittest discover -s sdk/python/tests; fi
run node scripts/gen-versions-table.mjs
# Template generators feed docs/template-catalog.md, gen-template-gallery/catalog-index.json
# and docs/self-host. CODEGEN_SKIP_TEMPLATES=1 opts out for local iteration.
if [ "${CODEGEN_SKIP_TEMPLATES:-off}" != on ]; then
	run go run ./scripts/gen-template-catalog-docs
	run go run ./scripts/gen-template-gallery
	run go run ./scripts/gen-template-platforms
	run go run ./scripts/gen-arm-compat
	run go run ./scripts/gen-arm-data
	run node scripts/gen-docs-pages.mjs
fi
# The route tree is gitignored, so this only proves it still generates.
if [ -d web/node_modules ]; then run node scripts/gen-route-tree.mjs; fi

if [ "$(snap)" != "$before" ]; then
	echo "generated files are stale. Fix: scripts/regen.sh -fix (or go run ./scripts/gen-api-reference), then git add the files below:" >&2
	git status --porcelain >&2
	fail=1
fi
[ "$fail" -eq 0 ] && echo "code-gen-check: clean"
exit "$fail"
