#!/usr/bin/env bash
# Weekly dependabot sweep: rebase when behind, auto-merge green patch/minor
# PRs, otherwise leave one marker comment, then upsert one digest issue.
# PRs labeled needs-review (major or security-relevant minor) are never touched.
# Env: REPO, GH_TOKEN, DRY_RUN (default true), DEPS_MAX_OPEN (default 12).
set -euo pipefail

REPO="${REPO:?REPO required}"
DRY_RUN="${DRY_RUN:-true}"
MAX_OPEN="${DEPS_MAX_OPEN:-12}"
MARK="<!-- deps-sweeper -->"
DIGEST_TITLE="Dependency digest"
digest=""

act() {
  if [ "$DRY_RUN" = "true" ]; then echo "[dry-run] $*"; else "$@"; fi
}

prs=$(gh pr list --repo "$REPO" --author "app/dependabot" --state open --limit 100 \
  --json number,title,mergeStateStatus,isDraft,labels,statusCheckRollup,url)
count=$(jq length <<<"$prs")
echo "open dependabot PRs: $count (cap $MAX_OPEN)"
handled=0

while read -r pr; do
  n=$(jq -r .number <<<"$pr")
  title=$(jq -r .title <<<"$pr")
  state=$(jq -r .mergeStateStatus <<<"$pr")
  handled=$((handled + 1))
  if [ "$handled" -gt "$MAX_OPEN" ]; then
    digest+="- #$n skipped, over the cap of $MAX_OPEN open PRs"$'\n'
    continue
  fi
  failing=$(jq -r '[.statusCheckRollup[]? | select(.conclusion=="FAILURE" or .conclusion=="TIMED_OUT") | (.name // .context)] | first // ""' <<<"$pr")
  pending=$(jq -r '[.statusCheckRollup[]? | select(.status=="IN_PROGRESS" or .status=="QUEUED" or .status=="PENDING")] | length' <<<"$pr")
  if jq -e '[.labels[]?.name] | index("needs-review")' <<<"$pr" >/dev/null; then
    digest+="- #$n held, labeled needs-review"$'\n'
    continue
  fi
  major=false
  # The update-type in dependabot's commit metadata beats the title, which can be reworded.
  if gh pr view "$n" --repo "$REPO" --json commits --jq '.commits[].messageBody' 2>/dev/null | grep -q 'update-type: version-update:semver-major'; then major=true; fi
  case "$title" in
    *"major"*) major=true ;;
  esac
  # Dependabot titles carry "from X to Y"; compare the leading major numbers.
  from=$(sed -nE 's/.* from v?([0-9]+)\..* to v?([0-9]+)\..*/\1/p' <<<"$title")
  to=$(sed -nE 's/.* from v?([0-9]+)\..* to v?([0-9]+)\..*/\2/p' <<<"$title")
  if [ -n "$from" ] && [ -n "$to" ] && [ "$from" != "$to" ]; then major=true; fi

  if [ "$state" = "BEHIND" ] || [ "$state" = "DIRTY" ]; then
    act gh pr comment "$n" --repo "$REPO" --body "@dependabot rebase"
    digest+="- #$n rebase requested ($state)"$'\n'
    continue
  fi
  if [ -n "$failing" ]; then
    body="$MARK
The check \`$failing\` is failing on this update. Next step: open the failing run from the checks tab, fix or pin the dependency, then comment \`@dependabot rebase\`."
    existing=$(gh pr view "$n" --repo "$REPO" --json comments --jq "[.comments[].body | select(contains(\"$MARK\"))] | length")
    if [ "$existing" = "0" ]; then act gh pr comment "$n" --repo "$REPO" --body "$body"; fi
    digest+="- #$n held, failing check: $failing"$'\n'
    continue
  fi
  if [ "$major" = "true" ]; then
    existing=$(gh pr view "$n" --repo "$REPO" --json comments --jq "[.comments[].body | select(contains(\"$MARK\"))] | length")
    if [ "$existing" = "0" ]; then
      act gh pr comment "$n" --repo "$REPO" --body "$MARK
Major update, never auto-merged. Next step: read the release notes, run the affected tests locally, then merge by hand."
    fi
    digest+="- #$n held, major update"$'\n'
    continue
  fi
  if [ "$pending" != "0" ]; then
    digest+="- #$n waiting, $pending checks still running"$'\n'
    continue
  fi
  act gh pr merge "$n" --repo "$REPO" --auto --squash
  digest+="- #$n auto-merge enabled"$'\n'
done < <(jq -c 'sort_by(.number) | .[]' <<<"$prs")

body="Weekly dependency sweep, open dependabot PRs: $count (cap $MAX_OPEN).

${digest:-No open dependency PRs.}
$MARK"
issue=$(gh issue list --repo "$REPO" --state open --search "\"$DIGEST_TITLE\" in:title" --json number,title --jq "[.[] | select(.title==\"$DIGEST_TITLE\")][0].number // empty")
if [ -n "$issue" ]; then
  act gh issue edit "$issue" --repo "$REPO" --body "$body"
else
  act gh issue create --repo "$REPO" --title "$DIGEST_TITLE" --body "$body"
fi
