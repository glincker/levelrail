#!/usr/bin/env bash
# Opens or updates the pull request that rolls the demo to a published release.
# Run from a checkout of the base branch. Merges the pull request, since the image is already verified.
# Usage: scripts/release/demo-bump-pr.sh <tag>   (needs GH_TOKEN and REPO)
set -euo pipefail

tag="${1:?release tag}"
repo="${REPO:?REPO}"
base="${DEMO_BUMP_BASE:-main}"
branch="${DEMO_BUMP_BRANCH:-chore/demo-version-bump}"
file=deploy/demo/Dockerfile
here="$(cd "$(dirname "$0")" && pwd)"

result="$("$here/demo-version.sh" bump "$tag" "$file")"
if [ "$result" != "bumped" ]; then
	echo "demo bump $result for $tag, nothing to do"
	exit 0
fi

open="$(gh pr list --repo "$repo" --head "$branch" --base "$base" --state open --json number --jq '.[0].number // empty')"
remote="$(git ls-remote origin "refs/heads/$branch" | cut -f1)"
if [ -n "$open" ] && [ -n "$remote" ]; then
	git fetch --quiet --depth=1 origin "$branch"
	pending="$(mktemp)"
	git show "FETCH_HEAD:$file" >"$pending"
	state="$("$here/demo-version.sh" bump "$tag" "$pending")"
	rm -f "$pending"
	if [ "$state" = "current" ]; then
		echo "pull request #$open already covers $tag"
		exit 0
	fi
fi

title="chore: roll the demo to $tag"
body="Bumps LEVELRAIL_VERSION in $file to ${tag#v}. The release image was verified as published. Merging deploys the demo."

git checkout --quiet -B "$branch"
git -c user.name="levelrail-release[bot]" -c user.email="levelrail-release[bot]@users.noreply.github.com" \
	commit --quiet -m "$title" -- "$file"
git push --quiet --force-with-lease="refs/heads/$branch:$remote" origin "HEAD:refs/heads/$branch"

if [ -n "$open" ]; then
	gh pr edit "$open" --repo "$repo" --title "$title" --body "$body"
else
	gh pr create --repo "$repo" --base "$base" --head "$branch" --title "$title" --body "$body"
fi

gh pr merge "$branch" --repo "$repo" --squash
