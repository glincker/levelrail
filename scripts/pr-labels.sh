#!/usr/bin/env bash
# Applies area/*, size/* and release labels to one PR through the API only.
# Why a script: actions/labeler cannot threshold or skip big PRs.
set -euo pipefail
: "${GH_TOKEN:?}" "${REPO:?}" "${PR:?}" "${HEAD_REF:?}"
here="$(cd "$(dirname "$0")/.." && pwd)"
# shellcheck disable=SC1091
. "$here/.github/label-policy.env"
for v in AREA_MIN_FILES AREA_MAX_PR_FILES RELEASE_BRANCH_REGEX SIZE_S SIZE_M SIZE_L SIZE_XL SIZE_IGNORE_REGEX; do
  [ -n "${!v:-}" ] || { echo "::error::$v unset"; exit 1; }
done

current="$(gh api --paginate "repos/$REPO/issues/$PR/labels" --jq '.[].name')"
want=""
is_release=0
if [[ "$HEAD_REF" =~ $RELEASE_BRANCH_REGEX ]]; then is_release=1; fi

files="$(mktemp)"; trap 'rm -f "$files"' EXIT
gh api --paginate "repos/$REPO/pulls/$PR/files?per_page=100" --jq '.[] | [.filename, (.additions + .deletions)] | @tsv' >"$files"
nfiles="$(wc -l <"$files" | tr -d ' ')"

if [ "$is_release" = 1 ]; then
  want="$want"$'\n'"release"$'\n'"size/xl"
elif [ "$nfiles" -le "$AREA_MAX_PR_FILES" ]; then
  while IFS='|' read -r label prefixes; do
    case "$label" in ''|\#*) continue ;; esac
    n=0
    for p in $prefixes; do
      c="$(cut -f1 "$files" | awk -v p="$p" 'index($0,p)==1' | wc -l | tr -d ' ')"
      n=$((n + c))
    done
    if [ "$n" -ge "$AREA_MIN_FILES" ]; then want="$want"$'\n'"$label"; fi
  done <"$here/.github/area-labels.conf"
fi

if [ "$is_release" = 0 ]; then
  lines="$(awk -F'\t' '{print $1"\t"$2}' "$files" | grep -Ev -- "$SIZE_IGNORE_REGEX" | awk -F'\t' '{s+=$2} END{print s+0}')"
  if   [ "$lines" -ge "$SIZE_XL" ]; then sz=xl
  elif [ "$lines" -ge "$SIZE_L" ];  then sz=l
  elif [ "$lines" -ge "$SIZE_M" ];  then sz=m
  elif [ "$lines" -ge "$SIZE_S" ];  then sz=s
  else sz=xs; fi
  want="$want"$'\n'"size/$sz"
fi

# Only touch labels this script owns, so type/* and human labels stay put.
owned_re='^(area/.*|size/(xs|s|m|l|xl|XXL|xxl)|release)$'
for l in $(printf '%s\n' "$current" | grep -E "$owned_re" || true); do
  printf '%s\n' "$want" | grep -qxF -- "$l" || gh api -X DELETE "repos/$REPO/issues/$PR/labels/$(printf '%s' "$l" | sed 's#/#%2F#g')" >/dev/null || true
done
for l in $(printf '%s\n' "$want" | sed '/^$/d'); do
  printf '%s\n' "$current" | grep -qxF -- "$l" || gh api -X POST "repos/$REPO/issues/$PR/labels" -f "labels[]=$l" >/dev/null || echo "::warning::could not add $l"
done
