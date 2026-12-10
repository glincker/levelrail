#!/usr/bin/env bash
# Fixture test for download-stats.sh. No network.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
out="$(mktemp -d)"
trap 'rm -rf "$out"' EXIT

STATS_FIXTURES="$root/scripts/testdata/download-stats" STATS_RELEASES=1 \
	bash "$root/scripts/download-stats.sh" "$out" >/dev/null

check() {
	jq -e "$1" "$out/stats.json" >/dev/null || { echo "FAIL: $1" >&2; cat "$out/stats.json" >&2; exit 1; }
}
check '.github.releases | length == 1 and .[0].tag == "v1.1.0"'
check '.github.releases[0] | .total_all == 28 and .total_installable == 18'
check '.github.releases[0].by_platform == {"linux-amd64": 8, "linux-arm64": 3}'
check '.github.releases[0].npm_cli_last_week == 4'
check '.github.total_all == 30'
check '.channels.dockerhub == (.channels.dockerhub | .server_pulls = 100 | .agent_pulls = null)'
check '.channels.homebrew_core.installs_30d == 9'
grep -q '^| v1.1.0 | 8 | 3 | 0 | 0 | 0 | 0 | 7 | 18 | 28 |$' "$out/stats.md" || { echo "FAIL: markdown row" >&2; cat "$out/stats.md" >&2; exit 1; }
echo "download-stats: ok"
