#!/bin/bash
# Fails when a commit in BASE..HEAD is authored or co-authored by an AI tool. A squash
# merge turns every commit author into a trailer, past the local hooks.
set -euo pipefail

bad='noreply@anthropic\.com|^(author|committer) claude |^(co-authored-by|claude-session|generated-by|assisted-by):.*(claude|anthropic)'
fail=0

for sha in $(git rev-list "$1..$2"); do
	if git log -1 --format='author %an <%ae>%ncommitter %cn <%ce>%n%B' "$sha" | grep -qiE "$bad"; then
		echo "AI attribution in commit $sha: rewrite it with a human author and no AI trailer."
		fail=1
	fi
done

[ "$fail" -eq 0 ] && echo "check-attribution: ok"
exit "$fail"
