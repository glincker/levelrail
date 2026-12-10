#!/usr/bin/env bash
# Collect public download counts per release and per platform. Reads public
# registry APIs only; nothing is collected from installed servers.
# Usage: scripts/download-stats.sh [outdir]   (writes stats.json and stats.md)
# Env: STATS_REPO, STATS_RELEASES (rows, default 10), STATS_FIXTURES (read
# <name>.json from this directory instead of the network), GH_TOKEN.
set -euo pipefail

repo="${STATS_REPO:-glincker/levelrail}"
limit="${STATS_RELEASES:-10}"
out="${1:-stats-out}"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
mkdir -p "$out"

# fetch <name> <url>: a channel that cannot be read becomes null, never a failure.
fetch() {
	if [ -n "${STATS_FIXTURES:-}" ]; then
		cp "$STATS_FIXTURES/$1.json" "$work/$1.json" 2>/dev/null || echo null >"$work/$1.json"
	elif ! curl -fsS --retry 2 --max-time 30 -o "$work/$1.json" "$2"; then
		echo "warning: could not read $1" >&2
		echo null >"$work/$1.json"
	fi
}

# GitHub is the primary source, so a failure here is fatal.
if [ -n "${STATS_FIXTURES:-}" ]; then
	cp "$STATS_FIXTURES/releases.json" "$work/releases.json"
else
	gh api --paginate "repos/$repo/releases?per_page=100" | jq -s add >"$work/releases.json"
fi

fetch docker_server https://hub.docker.com/v2/repositories/levelrail/levelrail/
fetch docker_agent https://hub.docker.com/v2/repositories/levelrail/levelrail-agent/
fetch brew https://formulae.brew.sh/api/formula/levelrail.json
fetch npm_cli https://api.npmjs.org/downloads/point/last-month/levelrail-cli
fetch npm_alias https://api.npmjs.org/downloads/point/last-month/levelrail
fetch npm_scoped https://api.npmjs.org/downloads/point/last-month/@levelrail/cli
fetch npm_mcp https://api.npmjs.org/downloads/point/last-month/levelrail-mcp
fetch npm_versions https://api.npmjs.org/versions/levelrail-cli/last-week

jq -n \
	--arg now "$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
	--arg repo "$repo" \
	--argjson limit "$limit" \
	--slurpfile releases "$work/releases.json" \
	--slurpfile ds "$work/docker_server.json" \
	--slurpfile da "$work/docker_agent.json" \
	--slurpfile brew "$work/brew.json" \
	--slurpfile nc "$work/npm_cli.json" \
	--slurpfile na "$work/npm_alias.json" \
	--slurpfile ns "$work/npm_scoped.json" \
	--slurpfile nm "$work/npm_mcp.json" \
	--slurpfile nv "$work/npm_versions.json" '
def kind:
	if test("\\.(sha256|sig|sigstore\\.json|intoto\\.jsonl)$") or test("^(checksums|package-checksums|release-manifest)") then "metadata"
	elif test("^lang-") then "language-pack"
	elif test("PKGBUILD$|flake\\.nix$|scoop\\.json$|^winget-") then "manifest"
	elif test("^install.*\\.(sh|ps1)$") then "script"
	elif test("\\.dmg$") then "desktop"
	elif test("^levelrail-agent-") then "agent"
	elif test("^levelrail-cli-") then "cli"
	elif test("^levelrail-linux-") then "server"
	else "other" end;
def platform:
	(capture("(?<os>linux|darwin|windows)-(?<arch>amd64|arm64)") | "\(.os)-\(.arch)")
	// (if test("\\.dmg$") then "darwin-arm64" else null end);
def total: map(.downloads) | add // 0;
def grouped(f): group_by(f) | map({key: (.[0] | f), value: total}) | from_entries;
($releases[0]
	| map(select(.draft | not))
	| map(
		(.assets | map({name, downloads: .download_count, kind: (.name | kind), platform: (.name | platform // "any")})) as $a
		| {tag: .tag_name, published: .published_at, prerelease,
			total_all: ($a | total),
			total_installable: ($a | map(select(.kind | IN("server", "cli", "agent", "desktop", "script"))) | total),
			by_platform: ($a | map(select(.kind | IN("server", "cli", "agent", "desktop"))) | grouped(.platform)),
			by_kind: ($a | grouped(.kind)),
			npm_cli_last_week: ($nv[0].downloads[.tag_name | ltrimstr("v")] // null),
			assets: ($a | map({name, downloads}))})
	| map(select(.assets | length > 0))) as $all
| {
	generated: $now,
	repo: $repo,
	downloads_total: (($all | map(.total_installable) | add // 0) + ($ds[0].pull_count // 0)),
	github: {total_all: ($all | map(.total_all) | add // 0), total_installable: ($all | map(.total_installable) | add // 0), releases: $all[:$limit]},
	channels: {
		dockerhub: {server_pulls: ($ds[0].pull_count // null), agent_pulls: ($da[0].pull_count // null), note: "lifetime per repository, not per version"},
		npm_last_month: {"levelrail-cli": ($nc[0].downloads // null), "levelrail": ($na[0].downloads // null), "@levelrail/cli": ($ns[0].downloads // null), "levelrail-mcp": ($nm[0].downloads // null), note: "includes mirrors and CI"},
		homebrew_core: {installs_30d: ($brew[0].analytics.install["30d"].levelrail // null), installs_365d: ($brew[0].analytics.install["365d"].levelrail // null), note: "opt-in analytics only"}
	},
	not_countable: {
		ghcr: "no public API for pull counts",
		homebrew_tap: "third party taps have no analytics",
		winget: "no public counts",
		scoop: "no counts of its own; its downloads appear in GitHub asset counts",
		aur_and_nix: "no counts of their own; their downloads appear in GitHub asset counts"
	}
}' >"$out/stats.json"

jq -r '
def n: if . == null then "n/a" else tostring end;
["linux-amd64", "linux-arm64", "darwin-amd64", "darwin-arm64", "windows-amd64", "windows-arm64"] as $p
| "# Download stats\n\nGenerated \(.generated). GitHub counts are lifetime per asset and include CI and verification downloads.\n",
"## GitHub releases (binaries and packages by platform)\n",
"| Release | \($p | join(" | ")) | scripts | installable | all assets |",
"|---|\($p | map("--:|") | join(""))--:|--:|--:|",
(.github.releases[] | . as $r | "| \(.tag) | \($p | map($r.by_platform[.] // 0 | tostring) | join(" | ")) | \(.by_kind.script // 0) | \(.total_installable) | \(.total_all) |"),
"\nDownloads (installable files plus Docker server pulls): \(.downloads_total).",
"\nAll releases: \(.github.total_installable) installable, \(.github.total_all) all assets.\n",
"## Other channels\n\n| Channel | Count |\n|---|--:|",
"| Docker Hub server pulls (lifetime) | \(.channels.dockerhub.server_pulls | n) |",
"| Docker Hub agent pulls (lifetime) | \(.channels.dockerhub.agent_pulls | n) |",
(.channels.npm_last_month | to_entries[] | select(.key != "note") | "| npm \(.key) (last month) | \(.value | n) |"),
"| Homebrew core installs (30 days) | \(.channels.homebrew_core.installs_30d | n) |",
"\n## Not countable\n",
(.not_countable | to_entries[] | "- \(.key): \(.value)")
' "$out/stats.json" >"$out/stats.md"

echo "wrote $out/stats.json and $out/stats.md"
