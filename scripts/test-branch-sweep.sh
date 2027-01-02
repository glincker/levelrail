#!/usr/bin/env bash
# Runs branch-sweep.sh against a throwaway repo with a stubbed gh.
# Usage: scripts/test-branch-sweep.sh
set -euo pipefail

src="$(cd "$(dirname "$0")" && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
fails=0
check() { # label, want, got
	if [ "$2" = "$3" ]; then echo "ok   $1"; else echo "FAIL $1: want '$2' got '$3'"; fails=1; fi
}

export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_SYSTEM=/dev/null
export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.invalid
export GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.invalid
git init -q "$tmp/work"
cd "$tmp/work"
commit() { GIT_COMMITTER_DATE="${2:-$(date +%s) +0000}" git commit -q --allow-empty -m "$1"; git rev-parse HEAD; }
base="$(commit base '1000000000 +0000')"
tip="$(commit tip)"
git update-ref refs/remotes/origin/main "$tip"
git checkout -q "$base"
old="$(commit old '1000000001 +0000')"
git checkout -q "$base"
new="$(commit new)"

row() { printf '%s\t%s\t%s\n' "$1" "${3:-false}" "$2" >>"$tmp/branches"; }
row main "$base"
row in-main "$base"
row just-created "$tip"
row 'odd#$(x)' "$base"
row moved "$base"
row keep/a "$base"
row release/1 "$base"
row release-please--x "$base"
row guarded "$base" true
row stack-base "$base"
row archive/a "$base"
row idle-ahead "$old"
row fresh-ahead "$new"
row open-pr "$base"
row squashed "$old"
row closed-fresh "$new"
printf '%s\t%s\t%s\t%s\n' open-pr OPEN false main child OPEN false stack-base \
	squashed MERGED false main closed-fresh CLOSED false main >"$tmp/prs"

mkdir "$tmp/bin"
cat >"$tmp/bin/gh" <<'STUB'
#!/usr/bin/env bash
case "$*" in
"pr list"*) cat "$STUB_DIR/prs" ;;
*"-X DELETE"*) echo "${4#*refs/heads/}" >>"$STUB_DIR/calls" ;;
*branches?per_page*) cat "$STUB_DIR/branches" ;;
*git/ref/heads/moved*) echo other ;;
*git/ref/heads/*) awk -F'\t' -v b="${2#*ref/heads/}" 'b == "odd%23%24%28x%29" { b = "odd#$(x)" } $1 == b { print $3 }' "$STUB_DIR/branches" ;;
*) echo main ;;
esac
STUB
chmod +x "$tmp/bin/gh"

run() {
	: >"$tmp/calls"
	: >"$tmp/summary"
	PATH="$tmp/bin:$PATH" STUB_DIR="$tmp" GITHUB_REPOSITORY=o/r STALE_DAYS=30 \
		KEEP_PREFIXES="keep/ release/" GITHUB_STEP_SUMMARY="$tmp/summary" \
		DRY_RUN="$1" "$src/branch-sweep.sh" >/dev/null
}
calls() { sort "$tmp/calls" | tr '\n' ' '; }

run true
check "dry run deletes nothing" "" "$(calls)"
check "dry run counts candidates" 1 "$(grep -c 'would be deleted: 4$' "$tmp/summary")"
run false
check "deletes only eligible branches" "in-main odd%23%24%28x%29 squashed " "$(calls)"
for b in idle-ahead archive/a moved just-created; do
	check "lists $b" 1 "$(grep -c "^- \`$b\`" "$tmp/summary")"
done
check "fresh branch ahead of main is silent" 0 "$(grep -c fresh-ahead "$tmp/summary" || true)"
exit "$fails"
