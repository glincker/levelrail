#!/usr/bin/env bash
# Checks the pre-push ref classification, verified-tree key and bundle skip helpers.
# No network and no real push. Usage: scripts/prepush_test.sh
set -uo pipefail
cd "$(dirname "$0")/.." || exit 2
# shellcheck source=scripts/lib/prepush.sh
. scripts/lib/prepush.sh

fail=0
Z=0000000000000000000000000000000000000000
A=1111111111111111111111111111111111111111
check() { # <name> <want> <got>
	[ "$2" = "$3" ] || { echo "FAIL: $1 want '$2' got '$3'"; fail=1; }
}
refs() { printf 'refs/heads/x %s %s %s\n' "$A" "$1" "$Z"; }

check "archive" light "$(refs refs/heads/archive/local/x | prepush_classify)"
check "work" light "$(refs refs/heads/work/k8s-a | prepush_classify)"
check "agent" light "$(refs refs/heads/worktree-agent-ab12 | prepush_classify)"
check "release" full "$(refs refs/heads/release/v1.5.16 | prepush_classify)"
check "main" full "$(refs refs/heads/main | prepush_classify)"
check "other" full "$(refs refs/heads/feat/x | prepush_classify)"
check "mixed" full "$( { refs refs/heads/work/a; refs refs/heads/release/v1; } | prepush_classify)"
check "delete only" full "$(printf '(delete) %s refs/heads/work/a %s\n' "$Z" "$A" | prepush_classify)"
check "empty" full "$(printf '' | prepush_classify)"

check "test-only" no "$(printf 'web/src/a.test.tsx\nweb/src/x/__tests__/b.ts\n' | prepush_needs_bundle && echo yes || echo no)"
check "locale" yes "$(printf 'web/src/locales/en/common.json\n' | prepush_needs_bundle && echo yes || echo no)"
check "source plus test" yes "$(printf 'web/src/a.test.ts\nweb/src/b.tsx\n' | prepush_needs_bundle && echo yes || echo no)"

_prepush_pr_state() { case "$1" in release/ready) echo ready ;; esac; }
covers() { prepush_ci_covers "$1" && echo yes || echo no; }
check "covers ready" yes "$(refs refs/heads/release/ready | covers origin)"
check "covers no pr" no "$(refs refs/heads/release/other | covers origin)"
check "covers other remote" no "$(refs refs/heads/release/ready | covers fork)"
check "covers main" no "$(refs refs/heads/main | covers origin)"
check "covers tag" no "$(refs refs/tags/v1 | covers origin)"
check "covers mixed" no "$( { refs refs/heads/release/ready; refs refs/heads/release/other; } | covers origin)"
check "covers empty" no "$(printf '' | covers origin)"
check "nested module" yes "$(prepush_nested_module coreapi/wire && echo yes || echo no)"
check "root module" no "$(prepush_nested_module internal/core && echo yes || echo no)"

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
export LEVELRAIL_VERIFIED_DIR="$tmp/v"
k1="$(prepush_verified_key origin/release/a scripts/lib/prepush.sh)"
k2="$(prepush_verified_key origin/release/b scripts/lib/prepush.sh)"
[ "$k1" != "$k2" ] || { echo "FAIL: base ref must change the key"; fail=1; }
prepush_verified_hit "$k1" && { echo "FAIL: hit before write"; fail=1; }
prepush_verified_write "$k1"
prepush_verified_hit "$k1" || { echo "FAIL: miss after write"; fail=1; }
prepush_verified_hit "$k2" && { echo "FAIL: other key hit"; fail=1; }
touch -t 200001010000 "$k1"
prepush_verified_hit "$k1" && { echo "FAIL: expired key hit"; fail=1; }

bgbase() { prepush_background_base "$1" || echo refused; }
check "bg release refused" refused "$(refs refs/heads/release/v1.7.5 | bgbase F)"
check "bg main refused" refused "$(refs refs/heads/main | bgbase F)"
check "bg work pins remote sha" "$A" "$(printf 'refs/heads/w %s refs/heads/work/a %s\n' "$Z" "$A" | bgbase F)"
check "bg new branch falls back" F "$(refs refs/heads/work/a | bgbase F)"

# Bundle checks reuse the existing build: both scripts run, a ratchet failure fails.
bw="$(mktemp -d)"
mkdir -p "$bw/scripts"
echo 'console.log("size")' >"$bw/scripts/check-bundle-size.js"
echo 'console.log("report")' >"$bw/scripts/bundle-report.js"
check "bundle runs both" "size report" "$(prepush_bundle_checks "$bw" | tr '\n' ' ' | sed 's/ $//')"
echo 'process.exit(1)' >"$bw/scripts/bundle-report.js"
prepush_bundle_checks "$bw" >/dev/null && { echo "FAIL: chunk ratchet failure passed"; fail=1; }
rm -rf "$bw"

# Web test selection: related under the cap, own tests only over it or on shared files.
wt="$(mktemp -d)"
mkdir -p "$wt/src/lib/__tests__"
touch "$wt/src/lib/a.test.ts" "$wt/src/lib/__tests__/b.test.tsx" "$wt/src/lib/\$id.test.ts"
plan() { printf '%s\n' "$@" | LEVELRAIL_PUSH_WEB_RELATED_MAX=2 prepush_web_test_plan "$wt"; }
body() { plan "$@" | sed 1d | tr '\n' ' ' | sed 's/ $//'; }
mode() { plan "$@" | sed -n '1s/ .*//p'; }
check "web under cap" related "$(mode web/src/lib/a.ts web/src/lib/c.ts)"
check "web under cap files" "src/lib/a.ts src/lib/c.ts" "$(body web/src/lib/a.ts web/src/lib/c.ts)"
check "web over cap" run "$(mode web/src/lib/a.ts web/src/lib/b.tsx web/src/lib/c.ts)"
check "web over cap siblings" "src/lib/__tests__/b.test.tsx src/lib/a.test.ts" "$(body web/src/lib/a.ts web/src/lib/b.tsx web/src/lib/c.ts)"
check "web shared file" run "$(mode web/src/test/setup.ts web/src/lib/a.ts)"
check "web shared file tests" "src/lib/a.test.ts" "$(body web/src/test/setup.ts web/src/lib/a.ts)"
check "web shared locale only" skip "$(mode web/src/locales/en/common.json)"
check "web still over cap" skip "$(mode web/src/lib/a.ts web/src/lib/b.tsx 'web/src/lib/$id.ts')"
check "web skip says why" yes "$(plan web/src/components/ui/card.tsx | grep -q 'shared file changed.*left to CI' && echo yes || echo no)"
check "web nothing" none "$(mode web/src/routeTree.gen.ts)"
rm -rf "$wt"

[ "$fail" -eq 0 ] && echo "prepush_test: ok"
exit "$fail"
