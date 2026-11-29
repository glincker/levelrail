#!/usr/bin/env bash
# Runs scripts/regen from a binary cached by source hash, so a commit that
# touches no generator input pays no compile. A compile error exits 70, which
# callers can tell apart from a real stale or failed generator (1).
set -uo pipefail
cd "$(git rev-parse --show-toplevel)" || exit 70
dir="$(git rev-parse --path-format=absolute --git-common-dir)/regen-bin"
mkdir -p "$dir" || exit 70
key="$(cat scripts/regen/*.go go.mod go.sum | shasum | cut -c1-16)"
bin="$dir/regen-$key"
if [ ! -x "$bin" ]; then
	tmp="$(mktemp "$dir/build.XXXXXX")" || exit 70
	if ! go build -trimpath -o "$tmp" ./scripts/regen; then
		rm -f "$tmp"
		exit 70
	fi
	mv -f "$tmp" "$bin"
	# Older builds are dead weight once the source changed.
	find "$dir" -name 'regen-*' ! -name "regen-$key" -mtime +1 -delete 2>/dev/null
fi
exec "$bin" "$@"
