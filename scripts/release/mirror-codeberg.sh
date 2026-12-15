#!/usr/bin/env bash
# Mirrors a release to a Forgejo host (Codeberg by default): git refs, one release per tag
# with its signed files, and latest.json on the mirror-meta branch.
# Usage: scripts/release/mirror-codeberg.sh <refs|release|listing|wiki|all> <tag> <asset-dir>
# Env: CODEBERG_TOKEN or CODEBERG_JWT (a short-lived OIDC token, tried first per channel), CODEBERG_OWNER (required), CODEBERG_REPO (levelrail),
#   CODEBERG_HOST (https://codeberg.org), CODEBERG_GIT_URL (override, tests only),
#   CODEBERG_DEFAULT_BRANCH (main), CODEBERG_META_BRANCH (mirror-meta).
# The token only travels in an Authorization header, never in a URL or argument list.
set -euo pipefail

mode="${1:?mode: refs|release|listing|wiki|all}"
tag="${2:?release tag, for example v1.2.3}"
dir="${3:-dist}"

[ -n "${CODEBERG_TOKEN:-}${CODEBERG_JWT:-}" ] || { echo "CODEBERG_TOKEN is not set, nothing to mirror" >&2; exit 0; }
owner="${CODEBERG_OWNER:?CODEBERG_OWNER is not set}"
repo="${CODEBERG_REPO:-levelrail}"
host="${CODEBERG_HOST:-https://codeberg.org}"
git_url="${CODEBERG_GIT_URL:-${host}/${owner}/${repo}.git}"
default_branch="${CODEBERG_DEFAULT_BRANCH:-main}"
meta_branch="${CODEBERG_META_BRANCH:-mirror-meta}"
api="${host}/api/v1/repos/${owner}/${repo}"

case "$tag" in
v[0-9]*) ;;
*) echo "refusing unexpected tag: $tag" >&2; exit 1 ;;
esac
case "$tag" in *[!A-Za-z0-9._-]*) echo "refusing unexpected tag: $tag" >&2; exit 1 ;; esac

CODEBERG_TOKEN="${CODEBERG_TOKEN:-}"
CODEBERG_JWT="${CODEBERG_JWT:-}"
[ -z "$CODEBERG_TOKEN" ] || echo "::add-mask::${CODEBERG_TOKEN}"
[ -z "$CODEBERG_JWT" ] || echo "::add-mask::${CODEBERG_JWT}"
export GIT_TERMINAL_PROMPT=0

# Header file so the credential never shows in a curl argument list.
hdr="$(mktemp)"
trap 'rm -f "$hdr"' EXIT
chmod 600 "$hdr"

set_api_auth() { printf 'header = "Authorization: %s %s"\n' "$1" "$2" >"$hdr"; }
# GIT_CONFIG_* keeps the header out of argv and out of .git/config.
set_git_auth() {
	local basic
	basic="$(printf '%s:x-oauth-basic' "$1" | base64 | tr -d '\n')"
	echo "::add-mask::${basic}"
	export GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=http.extraheader GIT_CONFIG_VALUE_0="Authorization: Basic ${basic}"
}

# Prefer the JWT per channel and fall back to the token when the host rejects it.
api_mode=token git_mode=token
if [ -n "$CODEBERG_JWT" ]; then
	set_api_auth Bearer "$CODEBERG_JWT"
	if [ "$(curl -sS -o /dev/null -w '%{http_code}' --config "$hdr" "${api}")" = 200 ]; then api_mode=jwt; fi
	set_git_auth "$CODEBERG_JWT"
	if git ls-remote "$git_url" HEAD >/dev/null 2>&1; then git_mode=jwt; fi
	echo "codeberg auth: api=${api_mode} git=${git_mode}"
fi
if [ "$api_mode" = token ]; then
	[ -n "$CODEBERG_TOKEN" ] || { echo "::warning::JWT rejected by the API and no token set"; exit 0; }
	set_api_auth token "$CODEBERG_TOKEN"
fi
if [ "$git_mode" = token ]; then
	[ -n "$CODEBERG_TOKEN" ] || { echo "::warning::JWT rejected by git and no token set"; exit 0; }
	set_git_auth "$CODEBERG_TOKEN"
fi
fail=0
warn() { echo "::warning::$*"; fail=1; }

call() { curl -sS --config "$hdr" --retry 3 --max-time 600 "$@"; }

resolve_ref() {
	if git rev-parse -q --verify "refs/remotes/origin/$1" >/dev/null; then echo "refs/remotes/origin/$1"
	elif git rev-parse -q --verify "refs/heads/$1" >/dev/null; then echo "refs/heads/$1"
	fi
}

push_refs() {
	local b src
	# Never --mirror: that would also send refs/pull/*.
	for b in "$default_branch" "release/${tag}"; do
		src="$(resolve_ref "$b")"
		if [ -z "$src" ]; then echo "branch $b not present here, skipped"; continue; fi
		git push "$git_url" "+${src}:refs/heads/${b}" || warn "push of branch $b failed"
	done
	git push "$git_url" 'refs/tags/*:refs/tags/*' || warn "push of tags failed"
}

release_id() {
	local out code
	out="$(mktemp)"
	code="$(call -o "$out" -w '%{http_code}' -H 'Accept: application/json' "${api}/releases/tags/${tag}")"
	if [ "$code" = 200 ]; then jq -r '.id' "$out"; fi
	rm -f "$out"
}

ensure_release() {
	local id pre=false
	id="$(release_id)"
	if [ -n "$id" ]; then echo "$id"; return; fi
	case "$tag" in *-*) pre=true ;; esac
	jq -n --arg t "$tag" --argjson p "$pre" '{tag_name:$t,name:$t,body:"",draft:false,prerelease:$p}' |
		call -X POST -H 'Content-Type: application/json' --data @- "${api}/releases" | jq -r '.id // empty'
}

upload_assets() {
	local id have f name
	id="$(ensure_release)"
	[ -n "$id" ] || { warn "could not create the release for $tag"; return; }
	have="$(call -H 'Accept: application/json' "${api}/releases/${id}" | jq -r '.assets[]?.name')"
	for name in levelrail-linux-amd64 levelrail-linux-arm64 levelrail-cli-linux-amd64 levelrail-cli-linux-arm64 \
		checksums.txt checksums.txt.sigstore.json images.json images.json.sigstore.json; do
		f="${dir}/${name}"
		if [ ! -f "$f" ]; then
			# The signed index files only exist from 1.7.5 on, so they may be absent.
			case "$name" in images.json*) ;; *) warn "expected release file $name is missing" ;; esac
			continue
		fi
		if printf '%s\n' "$have" | grep -Fxq "$name"; then echo "asset $name already present, skipped"; continue; fi
		call -f -o /dev/null -X POST -F "attachment=@${f}" "${api}/releases/${id}/assets?name=${name}" || warn "upload of $name failed"
	done
}

# Writes the stable entry at the top level and prereleases under beta, keeping the rest.
update_listing() {
	local work now cur new
	work="$(mktemp -d)"
	git init -q "$work"
	git -C "$work" remote add mirror "$git_url"
	if git -C "$work" fetch -q mirror "$meta_branch" 2>/dev/null; then
		git -C "$work" checkout -q -B "$meta_branch" FETCH_HEAD
	else
		git -C "$work" checkout -q --orphan "$meta_branch"
	fi
	now="${RELEASE_PUBLISHED_AT:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}"
	[ -f "$work/latest.json" ] || echo '{}' >"$work/latest.json"
	case "$tag" in
	*-*)
		cur="$(jq -r '.beta.tag // empty' "$work/latest.json")"
		if [ -n "$cur" ] && [ "$(printf '%s\n%s\n' "$cur" "$tag" | sort -V | tail -n1)" != "$tag" ]; then
			echo "listing already names beta $cur, not moving back to $tag"
			rm -rf "$work"
			return
		fi
		new="$(jq --arg t "$tag" --arg a "$now" '.beta={tag:$t,published_at:$a}' "$work/latest.json")" ;;
	*)
		cur="$(jq -r '.tag // empty' "$work/latest.json")"
		# A re-run of an older release must not move the listing backwards.
		if [ -n "$cur" ] && [ "$(printf '%s\n%s\n' "$cur" "$tag" | sort -V | tail -n1)" != "$tag" ]; then
			echo "listing already names $cur, not moving back to $tag"
			rm -rf "$work"
			return
		fi
		new="$(jq --arg t "$tag" --arg a "$now" '.tag=$t | .published_at=$a' "$work/latest.json")"
		;;
	esac
	printf '%s\n' "$new" >"$work/latest.json"
	git -C "$work" add latest.json
	if git -C "$work" diff --cached --quiet; then rm -rf "$work"; return; fi
	git -C "$work" -c user.name=release-bot -c user.email=release-bot@users.noreply.invalid commit -q -m "chore: listing for ${tag}"
	git -C "$work" push -q mirror "HEAD:refs/heads/${meta_branch}" || warn "push of ${meta_branch} failed"
	rm -rf "$work"
}

# Rebuilds the wiki from docs/*.md: front matter dropped, site style links turned into wiki links,
# asset images pointed at the mirrored files. README.md becomes Home.
update_wiki() {
	local work wiki_url src base f name wbranch
	src="${WIKI_SOURCE_DIR:-docs}"
	[ -d "$src" ] || { echo "no $src directory, wiki skipped"; return; }
	wiki_url="${CODEBERG_WIKI_GIT_URL:-${git_url%.git}.wiki.git}"
	base="${host}/${owner}/${repo}/raw/branch/${default_branch}/docs"
	work="$(mktemp -d)"
	git init -q "$work"
	git -C "$work" remote add wiki "$wiki_url"
	if ! git ls-remote "$wiki_url" HEAD 2>/dev/null | grep -q .; then
		# The wiki repository only exists after its first page.
		jq -n '{title:"Home",content_base64:("TGV2ZWxyYWlsIGRvY3MK"),message:"init wiki"}' |
			call -o /dev/null -X POST -H 'Content-Type: application/json' --data @- "${api}/wiki/new" || warn "could not start the wiki"
	fi
	wbranch="$(git ls-remote --symref "$wiki_url" HEAD 2>/dev/null | awk '/^ref:/{sub("refs/heads/","",$2); print $2; exit}')"
	wbranch="${wbranch:-main}"
	if git -C "$work" fetch -q wiki 2>/dev/null && git -C "$work" rev-parse -q --verify FETCH_HEAD >/dev/null; then
		git -C "$work" checkout -q -B "$wbranch" FETCH_HEAD
	else
		git -C "$work" checkout -q --orphan "$wbranch"
	fi
	find "$work" -maxdepth 1 -name '*.md' -type f -delete
	for f in "$src"/*.md; do
		name="$(basename "$f" .md)"
		[ "$name" = README ] && name=Home
		BASE="$base" perl -0pe '
			s/\A---\n.*?\n---\n//s;
			s{\]\(/?assets/}{](\Q$ENV{BASE}\E/assets/}g;
			s{\]\((?!https?:|mailto:|#)/?([A-Za-z0-9._-]+?)(?:\.mdx?)?(#[^)]*)?\)}{](\1\2)}g;
		' "$f" >"$work/${name}.md"
	done
	git -C "$work" add -A
	if git -C "$work" diff --cached --quiet; then rm -rf "$work"; echo "wiki already up to date"; return; fi
	git -C "$work" -c user.name=release-bot -c user.email=release-bot@users.noreply.invalid commit -q -m "docs: wiki for ${tag}"
	git -C "$work" push -q wiki "HEAD:refs/heads/${wbranch}" || warn "push of the wiki failed"
	rm -rf "$work"
}

case "$mode" in
refs) push_refs ;;
release) upload_assets ;;
listing) update_listing ;;
wiki) update_wiki ;;
all)
	push_refs
	upload_assets
	# The listing names a tag only once its files are really there.
	if [ "$fail" = 0 ]; then update_listing; fi
	update_wiki
	;;
*) echo "unknown mode: $mode" >&2; exit 1 ;;
esac
exit "$fail"
