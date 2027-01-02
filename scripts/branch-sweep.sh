#!/usr/bin/env bash
# Weekly stale branch sweep. Run inside a full clone with origin/<default> fetched.
# Env: GITHUB_REPOSITORY, GH_TOKEN, DRY_RUN (anything but "false" is a dry run),
# STALE_DAYS, GRACE_DAYS (default STALE_DAYS), KEEP_PREFIXES (space separated),
# GITHUB_STEP_SUMMARY (optional).
# Test: scripts/test-branch-sweep.sh
set -euf -o pipefail

: "${GITHUB_REPOSITORY:?}" "${STALE_DAYS:?}" "${KEEP_PREFIXES?}"
DRY_RUN="${DRY_RUN:-true}"
GRACE_DAYS="${GRACE_DAYS:-$STALE_DAYS}"
for n in "$STALE_DAYS" "$GRACE_DAYS"; do
	case "$n" in '' | *[!0-9]*) echo "STALE_DAYS and GRACE_DAYS must be numbers" >&2; exit 1 ;; esac
done

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
repo="repos/$GITHUB_REPOSITORY"
default="$(gh api "$repo" --jq .default_branch)"
git rev-parse --verify -q "refs/remotes/origin/$default^{commit}" >/dev/null ||
	{ echo "origin/$default is not fetched" >&2; exit 1; }
gh pr list --repo "$GITHUB_REPOSITORY" --state all --limit 5000 \
	--json headRefName,baseRefName,state,isCrossRepository \
	--jq '.[] | [.headRefName, .state, .isCrossRepository, .baseRefName] | @tsv' >"$tmp/prs"
gh api --paginate "$repo/branches?per_page=100" \
	--jq '.[] | [.name, .protected, .commit.sha] | @tsv' >"$tmp/branches"

cutoff=$(($(date +%s) - 10#$STALE_DAYS * 86400))
grace_cutoff=$(($(date +%s) - 10#$GRACE_DAYS * 86400))
count=0
: >"$tmp/deleted"
: >"$tmp/listed"

kept() {
	local p
	for p in $KEEP_PREFIXES release-please--; do
		case "$1" in "$p"*) return 0 ;; esac
	done
	return 1
}
note() { printf -- '- `%s` (%s)\n' "${2//\`/}" "$3" >>"$tmp/$1"; }
in_main() { git merge-base --is-ancestor "$1" "refs/remotes/origin/$default" 2>/dev/null; }
older() { # sha cutoff
	local t
	t="$(git log -1 --format=%ct "$1" -- 2>/dev/null)" && [ "$t" -lt "$2" ]
}
idle() { older "$1" "$cutoff"; }
remove() { # branch sha reason
	local enc now
	if [ "$DRY_RUN" != "false" ]; then
		echo "would delete $1 ($3)"
	else
		# Encoded so that "#" or "%" in a name cannot address a different ref.
		enc="$(jq -rn --arg b "$1" '$b | @uri | gsub("%2F"; "/")')"
		now="$(gh api "$repo/git/ref/heads/$enc" --jq .object.sha </dev/null)" || now=""
		if [ "$now" != "$2" ] || ! gh api -X DELETE "$repo/git/refs/heads/$enc" </dev/null >/dev/null; then
			note listed "$1" "$3, not deleted: moved, gone or refused"
			return 0
		fi
		echo "deleted $1 ($3)"
	fi
	note deleted "$1" "$3"
	count=$((count + 1))
}

while IFS=$'\t' read -r b protected sha; do
	if [ "$b" = "$default" ] || [ "$b" = main ] || [ "$protected" != "false" ] || kept "$b"; then
		continue
	fi
	states="$(B="$b" awk -F'\t' '$3 == "false" && $1 == ENVIRON["B"] { print $2 } $2 == "OPEN" && $4 == ENVIRON["B"] { print $2 }' "$tmp/prs" | sort -u | tr '\n' ' ')"
	reason=""
	case "$states" in
	*OPEN*) continue ;;
	*MERGED*) reason="merged PR" ;;
	"")
		if in_main "$sha"; then
			if ! older "$sha" "$grace_cutoff"; then
				note listed "$b" "no PR, all commits in $default, tip newer than $GRACE_DAYS days"
				continue
			fi
			reason="no PR, all commits in $default"
		elif idle "$sha"; then
			note listed "$b" "no PR, idle over $STALE_DAYS days, not in $default"
			continue
		else
			continue
		fi
		;;
	*)
		idle "$sha" || continue
		reason="closed unmerged, idle over $STALE_DAYS days"
		;;
	esac
	case "$b" in
	archive/*) note listed "$b" "$reason, archive is never deleted" ;;
	*) remove "$b" "$sha" "$reason" ;;
	esac
done <"$tmp/branches"

{
	echo "### Branch sweep"
	if [ "$DRY_RUN" != "false" ]; then
		echo "Dry run. Branches that would be deleted: $count"
	else
		echo "Branches deleted: $count"
	fi
	cat "$tmp/deleted"
	if [ -s "$tmp/listed" ]; then
		printf '\nLeft alone, review by hand (squash merged commits do not count as in %s):\n' "$default"
		cat "$tmp/listed"
	fi
} >>"${GITHUB_STEP_SUMMARY:-/dev/stdout}"
