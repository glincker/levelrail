#!/usr/bin/env bash
# Pure helpers for scripts/git-hooks/pre-push, split out so a shell test can
# exercise them without a real push. Source it. bash 3.2 compatible.

# Prints "light" when every pushed ref is an archive, work or agent branch,
# else "full". Deletions are ignored; no live ref at all means "full".
# Input: pre-push stdin lines "<local ref> <local sha> <remote ref> <remote sha>".
prepush_classify() { # reads stdin
	local _lref lsha rref _rsha seen=0 verdict=light
	while read -r _lref lsha rref _rsha; do
		[ -n "$rref" ] || continue
		case "$lsha" in *[!0]*) ;; *) continue ;; esac
		seen=1
		case "$rref" in
		refs/heads/archive/* | refs/heads/work/* | refs/heads/worktree-agent-*) ;;
		*) verdict=full ;;
		esac
	done
	if [ "$seen" -eq 0 ]; then echo full; else echo "$verdict"; fi
}

_prepush_sha() {
	if command -v shasum >/dev/null 2>&1; then shasum -a 256; else sha256sum; fi
}

# Machine-wide dir next to the slot dir, so it is shared by every worktree.
prepush_verified_dir() {
	local slots="${LEVELRAIL_SLOT_DIR:-${TMPDIR:-/tmp}/levelrail-slots}"
	echo "${LEVELRAIL_VERIFIED_DIR:-$(dirname "$slots")/levelrail-verified}"
}

# Prints the key file path for: tree hash, base ref, strictness knobs and a
# hash of the hook scripts, so editing a gate invalidates earlier passes.
prepush_verified_key() { # <base_ref> [script files...]
	local base="$1" tree scripts_hash dir
	shift
	tree="$(git rev-parse 'HEAD^{tree}' 2>/dev/null)" || return 1
	scripts_hash="$(cat "$@" 2>/dev/null | _prepush_sha | cut -c1-16)"
	dir="$(prepush_verified_dir)"
	printf '%s/%s\n' "$dir" "$(printf '%s|%s|%s|%s' "$tree" "$base" "$scripts_hash" "${LEVELRAIL_VERIFIED_EXTRA:-}" | _prepush_sha | cut -c1-40)"
}

_prepush_ttl() {
	local ttl="${LEVELRAIL_VERIFIED_TTL_HOURS:-24}"
	case "$ttl" in '' | *[!0-9]*) ttl=24 ;; esac
	echo "$ttl"
}

# True when the key file exists and is younger than the TTL.
prepush_verified_hit() { # <key file>
	local f="$1" ttl
	ttl="$(_prepush_ttl)"
	[ -f "$f" ] || return 1
	[ -z "$(find "$f" -mmin +$((ttl * 60)) 2>/dev/null)" ]
}

# Records a pass and drops expired keys.
prepush_verified_write() { # <key file>
	local f="$1" ttl
	ttl="$(_prepush_ttl)"
	mkdir -p "$(dirname "$f")" 2>/dev/null || return 0
	date +%s >"$f" 2>/dev/null || return 0
	find "$(dirname "$f")" -type f -mmin +$((ttl * 60)) -delete 2>/dev/null || true
}

# True when a changed web file needs the production bundle rebuilt; test-only
# files cannot move the bundle size. Input: one path per line on stdin.
prepush_needs_bundle() { # reads stdin
	local f
	while read -r f; do
		case "$f" in
		web/src/*.test.ts | web/src/*.test.tsx | web/src/*.spec.ts | web/src/*.spec.tsx | web/src/__tests__/* | web/src/*/__tests__/* | web/src/test/*) ;;
		web/src/*) return 0 ;;
		esac
	done
	return 1
}

# Both CI bundle checks over one existing build in $1 (the web dir): first load,
# then the per-chunk ratchet. Never builds, so the web tier stays one vite run.
prepush_bundle_checks() { # $1 = web dir with dist/ already built
	(cd "$1" && node scripts/check-bundle-size.js && node scripts/bundle-report.js)
}

# "ready" when an open, non-draft, same-repo PR to main exists for the branch and
# has no conflict, so its CI run really starts. Any gh error prints nothing.
_prepush_pr_state() { # <branch>
	command -v gh >/dev/null 2>&1 || return 0
	gh pr list --head "$1" --base main --state open --json isDraft,isCrossRepository,mergeable \
		--jq '[.[] | select((.isCrossRepository | not) and (.isDraft | not) and .mergeable != "CONFLICTING")] | if length == 1 then "ready" else empty end' 2>/dev/null || true
}

# True only when CI tests every pushed ref: origin, a branch other than main,
# with a ready PR. Anything unknown is false, so the local tests run.
prepush_ci_covers() { # <remote name>; reads pre-push stdin lines
	local remote="$1" _lref lsha rref _rsha seen=0
	[ "$remote" = origin ] || return 1
	while read -r _lref lsha rref _rsha; do
		[ -n "$rref" ] || continue
		case "$lsha" in *[!0]*) ;; *) continue ;; esac
		case "$rref" in
		refs/heads/main | refs/heads/master) return 1 ;;
		refs/heads/*) ;;
		*) return 1 ;;
		esac
		[ "$(_prepush_pr_state "${rref#refs/heads/}" </dev/null)" = ready ] || return 1
		seen=1
	done
	[ "$seen" -eq 1 ]
}

# True when the directory belongs to a module other than the root one.
prepush_nested_module() { # <dir>
	local d="$1"
	while [ -n "$d" ] && [ "$d" != . ] && [ "$d" != / ]; do
		[ -f "$d/go.mod" ] && return 0
		d="$(dirname "$d")"
	done
	return 1
}

# prepush_background_base <fallback sha>: reads the pushed refs on stdin. Fails for
# main, master and release refs (they never detach); else prints the remote sha the
# push starts from, pinned before the ref moves, or the fallback for a new branch.
prepush_background_base() {
	local base="" _l _ls ref sha
	while read -r _l _ls ref sha; do
		case "$ref" in refs/heads/main | refs/heads/master | refs/heads/release/*) return 1 ;; esac
		case "$sha" in "" | *[!0]*) [ -z "$base" ] && base="$sha" ;; esac
	done
	printf '%s\n' "${base:-$1}"
}
