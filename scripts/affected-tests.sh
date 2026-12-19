#!/usr/bin/env bash
# Runs go test only for packages that actually changed since a base ref,
# plus every package that transitively imports one of them (via a
# source, internal test, or external test import), instead of the full
# ./... suite. A change to a low-level package still exercises its real
# callers; a change to a leaf package (most dev-agent work) exercises
# only itself and whatever consumes it, not every unrelated package in
# the module.
#
# This exists because full-suite `go test ./... -race` runs were eating
# most of the wall-clock time on every dev/QA iteration in this repo,
# including on packages nobody touched. CI (.github/workflows/ci.yml)
# already runs the real full suite on every push/PR; this script is for
# local/agent iteration, not a replacement for that.
#
# Usage:
#   scripts/affected-tests.sh                  # diff against origin/main, race on
#   scripts/affected-tests.sh HEAD~3            # diff against a specific ref
#   scripts/affected-tests.sh origin/main -- -run TestFoo -v
#
# Exits 0 with a message and does nothing if no .go files changed.

set -euo pipefail

repo_root="$(git rev-parse --show-toplevel)"
cd "$repo_root"

base="${1:-origin/main}"
if [ "$#" -gt 0 ]; then
  shift
fi
extra_args=("$@")

# One shared selector (cached import graph, test imports, embedded files,
# guards) instead of a second copy of the closure logic here.
# AFFECTED_FULL=1 runs the whole module.
affected_out="$(scripts/affected-go-packages.sh "$base" 2>/dev/null || echo ALL)"
if [ -z "$affected_out" ]; then
  echo "affected-tests.sh: no affected Go package since $base, nothing to run" >&2
  exit 0
fi
if [ "$affected_out" = "ALL" ]; then
  echo "affected-tests.sh: change cannot be scoped, running ./..." >&2
  go test -race ./... "${extra_args[@]}"
  exit $?
fi

mapfile -t pkgs <<<"$affected_out"
echo "affected-tests.sh: ${#pkgs[@]} affected package(s) (incl. transitive importers):" >&2
printf '  %s\n' "${pkgs[@]}" >&2

go test -race "${pkgs[@]}" "${extra_args[@]}"
