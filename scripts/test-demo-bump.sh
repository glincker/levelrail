#!/usr/bin/env bash
# Checks the demo version bump and its pull request flow against a local remote and a fake gh.
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
version="$root/scripts/release/demo-version.sh"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
fail() { echo "FAIL: $*" >&2; exit 1; }

file="$tmp/Dockerfile"
# shellcheck disable=SC2016 # the placeholder is literal Dockerfile text
printf 'ARG LEVELRAIL_VERSION=v1.5.9\nFROM x:${LEVELRAIL_VERSION}\n' >"$file"
[ "$("$version" bump v1.5.10 "$file")" = bumped ] || fail "newer tag must bump"
[ "$("$version" current "$file")" = v1.5.10 ] || fail "bumped value"
grep -q '^FROM x:' "$file" || fail "other lines must survive"
[ "$("$version" bump v1.5.10 "$file")" = current ] || fail "same tag is a no-op"
[ "$("$version" bump v1.5.9 "$file")" = current ] || fail "older tag must not downgrade"
[ "$("$version" bump v2.0.0-rc.1 "$file")" = skipped ] || fail "prerelease is skipped"
"$version" current "$root/deploy/demo/Dockerfile" >/dev/null || fail "real Dockerfile must parse"
echo "ok: bump"

mkdir "$tmp/bin"
cat >"$tmp/bin/gh" <<'FAKE'
#!/usr/bin/env bash
echo "$2" >>"$GH_LOG"
case "$2" in
list) if [ -f "$GH_LOG.open" ]; then echo 7; fi ;;
create) : >"$GH_LOG.open" ;;
esac
FAKE
chmod +x "$tmp/bin/gh"
export PATH="$tmp/bin:$PATH" GH_LOG="$tmp/gh.log" REPO=example/repo GIT_CONFIG_GLOBAL=/dev/null
export DEMO_BUMP_BASE=trunk

# The throwaway remote is cloned from a seeded repository, so the test only publishes the bot branch.
git init --quiet -b trunk "$tmp/seed"
mkdir -p "$tmp/seed/deploy/demo"
printf 'ARG LEVELRAIL_VERSION=v1.0.0\n' >"$tmp/seed/deploy/demo/Dockerfile"
git -C "$tmp/seed" add deploy/demo/Dockerfile
git -C "$tmp/seed" -c user.name=t -c user.email=t@example.invalid commit --quiet -m "chore: seed"
git clone --quiet --bare "$tmp/seed" "$tmp/remote.git"
git clone --quiet "$tmp/remote.git" "$tmp/work"
cd "$tmp/work"

run() { git checkout --quiet trunk; "$root/scripts/release/demo-bump-pr.sh" "$1" >/dev/null; }
remote_ref() { git -C "$tmp/remote.git" rev-parse "$1"; }
base="$(remote_ref trunk)"

run v1.1.0
first="$(remote_ref chore/demo-version-bump)"
run v1.1.0
[ "$(remote_ref chore/demo-version-bump)" = "$first" ] || fail "rerun must not update the branch"
run v1.2.0
run v1.1.5
git -C "$tmp/remote.git" show chore/demo-version-bump:deploy/demo/Dockerfile | grep -qx 'ARG LEVELRAIL_VERSION=v1.2.0' || fail "pending bump must hold the newest tag"
[ "$(grep -c '^create$' "$GH_LOG")" = 1 ] || fail "exactly one pull request is created"
[ "$(grep -c '^edit$' "$GH_LOG")" = 1 ] || fail "newer release updates the pull request"
[ "$(remote_ref trunk)" = "$base" ] || fail "base branch must not move"
echo "ok: pull request flow"
