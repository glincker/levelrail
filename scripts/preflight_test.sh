#!/usr/bin/env bash
# Checks the path-to-guard mapping in scripts/preflight.sh with fixture file lists.
# Usage: scripts/preflight_test.sh
set -uo pipefail
cd "$(dirname "$0")/.." || exit 2

fail=0
# expect "<files, space separated>" "<guards that must be selected>" "<guards that must not>"
expect() {
	local files="$1" want="$2" nowant="$3" got g
	# shellcheck disable=SC2086 # files is a space separated fixture list
	got="$(printf '%s\n' $files | scripts/preflight.sh --stdin --plan | tr '\n' ' ')"
	for g in $want; do
		case " $got" in *" $g "*) ;; *) echo "FAIL: [$files] missing $g (got: $got)"; fail=1 ;; esac
	done
	for g in $nowant; do
		case " $got" in *" $g "*) echo "FAIL: [$files] unexpected $g (got: $got)"; fail=1 ;; esac
	done
}

expect "cmd/levelrail-cli/ddns.go" "dashes clitree fanin execgate codegen" "docs locales catalog"
expect "internal/clitree/tree.go" "clitree" "catalog"
expect "internal/catalog/templates/x.go" "catalog logos validate-templates codegen" "clitree locales"
expect "web/src/lib/templateLogos.ts" "catalog logos" "fanin execgate"
expect "internal/runtimesettings/registry.go" "runtimesettings codegen fanin" "docs"
expect "internal/api/routes_foo.go" "codegen fanin" "clitree"
expect "web/src/locales/en/common.json" "locales" "fanin codegen"
expect "web/src/i18n/index.ts" "locales" "docs"
expect "docs/self-host/seaweedfs.mdx" "docs codegen" "fanin locales"
expect "scripts/newtool/main.go" "fanin execgate" "docs"
expect "internal/agentupdate/agentupdate.go" "agentupdate" "docs locales"
expect "cmd/levelrail-agent/main.go" "agentupdate" "docs"
expect "scripts/idle-footprint-baseline.json" "perfbudget" "fanin docs"
expect "web/vite.config.ts" "perfbudget" "fanin"
# Manifest-derived codegen triggers: the old regex missed registry/ and the CLI.
expect "registry/templates/stash/manifest.compose.yaml" "codegen" "clitree locales"
expect "scripts/gen-template-gallery/main.go" "codegen" "clitree locales"
expect "README.txt" "dashes" "docs codegen fanin execgate clitree"

# perfbudget sums file bytes: 300 files of 100 bytes are 0.03 MB, but du would count 300 blocks.
pb="$(mktemp -d)"
mkdir -p "$pb/scripts" "$pb/web/dist" && cp scripts/check-perf-budget.sh "$pb/scripts/" && git -C "$pb" init -q
printf 'web_dist_mb 0.1\n' >"$pb/scripts/perf-budget.txt"
for i in $(seq 300); do head -c 100 /dev/zero >"$pb/web/dist/$i.js"; done
(cd "$pb" && BUDGET_MODE=fail bash scripts/check-perf-budget.sh >/dev/null) || { echo "FAIL: perfbudget measures disk blocks, not bytes"; fail=1; }
# It measures the packed embed on a copy: 200 kB of zeros packs to almost nothing, and dist stays raw.
if command -v node >/dev/null 2>&1; then
	mkdir -p "$pb/web/scripts" && cp web/scripts/pack-embed.mjs "$pb/web/scripts/"
	echo '<html></html>' >"$pb/web/dist/index.html" && head -c 200000 /dev/zero >"$pb/web/dist/big.js"
	(cd "$pb" && BUDGET_MODE=fail bash scripts/check-perf-budget.sh >/dev/null) || { echo "FAIL: perfbudget measures raw dist, not the packed embed"; fail=1; }
	[ -f "$pb/web/dist/big.js" ] || { echo "FAIL: perfbudget packed web/dist in place"; fail=1; }
fi
rm -rf "$pb"

[ "$fail" -eq 0 ] && echo "preflight_test: ok"
exit "$fail"
