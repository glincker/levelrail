#!/usr/bin/env bash
#
# refresh.sh: recapture only the demo screenshots affected by changed files.
# Reads manifest.json (id, route, viewport, scenario, output, source globs),
# selects ids, then runs capture-demo.sh ONCE per scenario (one demo control
# plane, one browser session per theme) with ONLY=<ids>. Images are replaced in
# place; input hashes live in manifest.hashes.json so unchanged screens are skipped.
#
#   refresh.sh --list
#   refresh.sh --changed [BASE] [--dry-run] [--preview DIR] [--force]
#   refresh.sh --ids a,b [--dry-run] [--preview DIR]
#   refresh.sh --files f1,f2 --dry-run        (pretend these files changed)
#   refresh.sh --check [BASE]                 (exit 1 when a screenshot is stale)
#   add --all to include shots with an empty usedIn (default: skipped)
#
# Env: PREVIEW_WIDTH (default 800), PREVIEW_MAX_KB (default 180), MIN_FREE_PERCENT
# (default 7, mirrors the demo control plane disk guard; never lowered here).
# Writes only to docs/assets/screenshots, the hash sidecar and the --preview dir.
set -uo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
MANIFEST="$SCRIPT_DIR/manifest.json"
HASHES="$SCRIPT_DIR/manifest.hashes.json"
SEL() { python3 "$SCRIPT_DIR/refresh_select.py" "$MANIFEST" "$HASHES" "$@"; }
log() { echo "[refresh.sh] $*"; }
die() { log "ERROR: $*"; exit 1; }

MODE="" BASE="" IDS="" FILES="" PREVIEW="" DRY=0 FORCE=0 CHECK=0
while [ $# -gt 0 ]; do
  case "$1" in
    --list) MODE=list ;;
    --changed) MODE=changed; if [ $# -gt 1 ] && [[ "$2" != --* ]]; then BASE="$2"; shift; fi ;;
    --check) MODE=changed; DRY=1; CHECK=1; if [ $# -gt 1 ] && [[ "$2" != --* ]]; then BASE="$2"; shift; fi ;;
    --ids) MODE=ids; IDS="${2:-}"; shift ;;
    --files) FILES="${2:-}"; MODE="${MODE:-changed}"; shift ;;
    --preview) PREVIEW="${2:-}"; shift ;;
    --dry-run) DRY=1 ;;
    --force) FORCE=1 ;;
    --all) export ALL_SHOTS=1 ;;
    -h|--help) sed -n '2,19p' "$0"; exit 0 ;;
    *) die "unknown argument: $1" ;;
  esac
  shift
done
[ -n "$MODE" ] || die "give --list, --changed or --ids (see --help)"
cd "$REPO_ROOT" || exit 1

if [ "$MODE" = list ]; then SEL list; exit 0; fi

# --- select ----------------------------------------------------------------
SELECTED=()
if [ "$MODE" = ids ]; then
  for id in ${IDS//,/ }; do SELECTED+=("$id"); done
  [ ${#SELECTED[@]} -gt 0 ] || die "--ids needs a comma list"
  for id in "${SELECTED[@]}"; do SEL hash "$id" >/dev/null 2>&1 || die "unknown id: $id"; done
else
  if [ -n "$FILES" ]; then
    IFS=, read -r -a CHANGED <<<"$FILES"
  else
    [ -n "$BASE" ] || BASE="$(git merge-base HEAD origin/main 2>/dev/null)" || die "no origin/main; pass a BASE"
    CHANGED=()
    while IFS= read -r f; do CHANGED+=("$f"); done < <({ git diff --name-only "$BASE"; git ls-files -o --exclude-standard; } | sort -u)
  fi
  [ ${#CHANGED[@]} -gt 0 ] || { log "no changed files, nothing to do"; exit 0; }
  while IFS=$'\t' read -r id why; do
    [ -n "$id" ] || continue
    if [ "$FORCE" = 0 ] && [ -z "$FILES" ] && SEL fresh "$id" 2>/dev/null; then
      log "skip $id (inputs hash unchanged)"; continue
    fi
    SELECTED+=("$id"); log "select $id (matched $why)"
  done < <(SEL select-files "${CHANGED[@]}")
fi
[ ${#SELECTED[@]} -gt 0 ] || { log "no screens affected"; exit 0; }
ONLY_LIST="$(IFS=,; echo "${SELECTED[*]}")"
if [ "$DRY" = 1 ]; then log "dry run: would capture $ONLY_LIST"; exit "$CHECK"; fi

# --- disk guard (same floor as the demo control plane) -------------------------
FREE="$(df -Pk "$REPO_ROOT" | awk 'NR==2 {gsub("%","",$5); print 100-$5}')"
[ "$FREE" -ge "${MIN_FREE_PERCENT:-7}" ] || die "only ${FREE}% disk free, the demo control plane would refuse (507). Free space first."

# --- before images ---------------------------------------------------------------
SHOTS_DIR="docs/assets/screenshots"
if [ -n "$PREVIEW" ]; then
  mkdir -p "$PREVIEW/before" "$PREVIEW/after" || exit 1
  for id in "${SELECTED[@]}"; do
    git show "HEAD:$SHOTS_DIR/$id.png" >"$PREVIEW/before/$id.png" 2>/dev/null || rm -f "$PREVIEW/before/$id.png"
  done
fi

# --- capture, one run per scenario --------------------------------------------------
FAILED=0
PICK='.shots[] | select(.id as $i | $ids | contains("," + $i + ","))'
SCENARIOS="$(jq -r --arg ids ",$ONLY_LIST," "[$PICK | .scenario] | unique[]" "$MANIFEST")" || die "could not read scenarios from the manifest"
[ -n "$SCENARIOS" ] || die "no scenario found for $ONLY_LIST, nothing captured"
for scenario in $SCENARIOS; do
  ids="$(jq -r --arg s "$scenario" --arg ids ",$ONLY_LIST," "[$PICK | select(.scenario==\$s) | .id] | join(\",\")" "$MANIFEST")" || die "could not read ids for $scenario"
  log "capturing [$ids] scenario=$scenario"
  if ONLY="$ids" SCENARIO="$scenario" "$SCRIPT_DIR/capture-demo.sh"; then
    IFS=, read -r -a arr <<<"$ids"
    SEL stamp "${arr[@]}"
  else
    FAILED=1; log "capture failed for scenario $scenario, hashes not updated"
  fi
done
[ "$FAILED" = 0 ] || exit 1

# --- preview ------------------------------------------------------------------------
if [ -n "$PREVIEW" ]; then
  W="${PREVIEW_WIDTH:-800}"; CAP=$(( ${PREVIEW_MAX_KB:-180} * 1024 ))
  # Resize, strip metadata and reduce colors; fall back to JPEG when still over the cap.
  shrink() {
    local src="$1" dst="$2"
    magick "$src" -resize "${W}x>" -strip -colors 160 "PNG8:$dst" 2>/dev/null || return 1
    if [ "$(wc -c <"$dst")" -gt "$CAP" ]; then
      rm -f "$dst"; dst="${dst%.png}.jpg"
      magick "$src" -resize "${W}x>" -strip -quality 70 "$dst" 2>/dev/null || return 1
    fi
    echo "$dst"
  }
  MD="$PREVIEW/preview.md"
  { echo "| Screen | Before | After |"; echo "| --- | --- | --- |"; } >"$MD"
  for id in "${SELECTED[@]}"; do
    after="$(shrink "$SHOTS_DIR/$id.png" "$PREVIEW/after/$id.png")" || { log "could not shrink $id"; continue; }
    if [ -f "$PREVIEW/before/$id.png" ]; then
      before="$(shrink "$PREVIEW/before/$id.png" "$PREVIEW/before/$id.small.png")" && rm -f "$PREVIEW/before/$id.png"
      echo "| $id | ![before](before/$(basename "$before")) | ![after](after/$(basename "$after")) |" >>"$MD"
    else
      echo "| $id | new | ![after](after/$(basename "$after")) |" >>"$MD"
    fi
  done
  log "preview written: $MD (demo data only; upload the images, then paste the table)"
fi
log "done: $ONLY_LIST"
