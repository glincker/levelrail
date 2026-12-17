#!/usr/bin/env bash
# Usage: scripts/screenshots/publish.sh TARGET_DIR (see publish.py). Never edits any repo.
set -euo pipefail
exec python3 "$(dirname "${BASH_SOURCE[0]}")/publish.py" "$@"
