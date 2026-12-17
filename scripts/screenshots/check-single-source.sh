#!/usr/bin/env bash
# Read-only: lists images that duplicate a canonical screenshot outside docs/assets/screenshots,
# and references in README, docs, scripts and web that name a screenshot at another path.
set -uo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/../.."
canon=docs/assets/screenshots
found=""
sums="$(for f in "$canon"/*.png; do echo "$(shasum "$f" | cut -d' ' -f1) $(basename "$f")"; done)"
while read -r f; do
  [ -f "$f" ] || continue
  dup="$(printf '%s\n' "$sums" | grep "^$(shasum "$f" | cut -d' ' -f1) " | head -1 | cut -d' ' -f2)"
  [ -n "$dup" ] && found="$found
duplicate of $canon/$dup: $f"
done < <(git ls-files '*.png' '*.webp' '*.jpg' | grep -v "^$canon/")
names="$(ls "$canon" | sed -n 's/\.png$//p; ' | sed 's/-light$//; s/-dark$//' | sort -u | paste -sd'|' -)"
refs="$(grep -rnE "[A-Za-z0-9_./-]+/($names)(-light|-dark)?\.(png|webp)" README.md docs scripts web/src 2>/dev/null \
  | grep -v "assets/screenshots/" | grep -v "^docs/assets/" | grep -v "^scripts/screenshots/\(shots\|manifest\|check\|publish\|capture\|carousel\)" | sed 's/^/reference outside canonical path: /')"
found="$found
$refs"
found="$(printf '%s\n' "$found" | sed '/^$/d')"
if [ -n "$found" ]; then printf '%s\n' "$found"; exit 1; fi
echo "check-single-source: ok"
