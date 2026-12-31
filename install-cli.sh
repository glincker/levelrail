#!/bin/sh
# Download install-cli.sh and checksums.txt from the latest GitHub release, verify, then: sh install-cli.sh
#
# Installs levelrail-cli, the client for an already-running Levelrail
# control plane. This is the client, not the server: it needs no root,
# no systemd, no Docker. See install.sh for the server.
#
# Also links `lrail` (the short name) to levelrail-cli, installs shell
# completions for bash, zsh and fish and man pages, so tab works at once.
# Running it again upgrades in place.
#
# Usage: install-cli.sh [--force] [--no-completions] [--no-man] [--uninstall]
#   --force           continue even if an existing levelrail-cli looks newer
#   --no-completions  do not install shell completions
#   --no-man          do not install man pages
#   --uninstall       remove what an earlier run installed
#
# Env overrides:
#   PREFIX                   install under PREFIX/bin, PREFIX/share (man pages,
#                            completions). Root is only needed when PREFIX is
#                            a system dir. Default: /usr/local as root, else
#                            $HOME/.local
#   LEVELRAIL_VERSION        release tag to install, e.g. v0.3.0
#   LEVELRAIL_CHANNEL        stable or beta, same meaning as install.sh
#   LEVELRAIL_CLI_INSTALL_DIR  where the binary goes, an absolute path (default:
#                            /usr/local/bin as root, otherwise $HOME/.local/bin,
#                            no root needed). Without PREFIX, completions and man
#                            pages are skipped (with a notice) and the install
#                            record sits next to the binary. PREFIX must also be absolute.
#   With no signature bundle, releases named by a mirror's /latest, and releases from
#                            LEVELRAIL_SIGNED_FROM (default 0.2.0) up fail closed.
#   LEVELRAIL_UNSAFE_INSTALL_WITHOUT_SIGNATURE=1  test and recovery only: install on the
#                            checksum alone when the signature bundle cannot be fetched.
#                            Prints a loud warning. When the bundle downloads, cosign still
#                            verifies it.
#   LEVELRAIL_BINARY_FILE    install this local binary instead of downloading
#   LEVELRAIL_UNSAFE_INSTALL_WITHOUT_CHECKSUM=1  test and recovery only: install even when
#                            checksums.txt is missing or does not list the binary. The
#                            binary is NOT verified; prints a loud warning.
#   APP_INSTALL_VERIFY       signature check on checksums.txt (cosign keyless),
#                            same meaning as install.sh: auto, require, or off
#   LEVELRAIL_RELEASE_BASE_URL  download release assets from this https mirror
#                            instead of GitHub; with no LEVELRAIL_VERSION the
#                            newest tag is read from <base>/latest
#   LEVELRAIL_MODIFY_PATH=1  when the install dir is not on PATH, append the
#                            export line to your shell profile (default: only
#                            print it, never edit files)
#
# Windows: use install-cli.ps1 (irm https://github.com/glincker/levelrail/releases/latest/download/install-cli.ps1 | iex)

set -eu

REPO="glincker/levelrail"
BINARY_NAME="levelrail-cli"
SHORT_NAME="lrail"

log() { printf '%s\n' "$*"; }
warn() { printf 'warning: %s\n' "$*" >&2; }
fatal() {
	printf 'error: %s\n' "$*" >&2
	exit 1
}

# Absolute-path guard: a relative dir would resolve against whatever cwd the
# installer runs in, and an install record could then point anywhere.
require_absolute() {
	case "$2" in
	/*) ;;
	*) fatal "$1 must be an absolute path, got: $2" ;;
	esac
}

USER_DEFAULT=0
CUSTOM_DIR=0
if [ -n "${PREFIX:-}" ]; then
	require_absolute PREFIX "$PREFIX"
fi
if [ -n "${LEVELRAIL_CLI_INSTALL_DIR:-}" ]; then
	require_absolute LEVELRAIL_CLI_INSTALL_DIR "$LEVELRAIL_CLI_INSTALL_DIR"
	INSTALL_DIR="${LEVELRAIL_CLI_INSTALL_DIR%/}"
	CUSTOM_DIR=1
elif [ -n "${PREFIX:-}" ]; then
	INSTALL_DIR="${PREFIX%/}/bin"
elif [ "$(id -u)" -eq 0 ]; then
	INSTALL_DIR="/usr/local/bin"
else
	[ -n "${HOME:-}" ] || fatal "HOME is not set. Set PREFIX or LEVELRAIL_CLI_INSTALL_DIR to an absolute path."
	INSTALL_DIR="${HOME}/.local/bin"
	USER_DEFAULT=1
fi
# A custom install dir without PREFIX has no share dir: guessing a sibling
# one would write outside what the user named.
if [ -n "${PREFIX:-}" ]; then
	SHARE_DIR="${PREFIX%/}/share"
elif [ "$CUSTOM_DIR" -eq 1 ]; then
	SHARE_DIR=""
else
	SHARE_DIR="$(dirname "$INSTALL_DIR")/share"
fi
FISH_USER_DIR=""
if [ "$USER_DEFAULT" -eq 1 ]; then
	FISH_USER_DIR="${HOME}/.config/fish/completions"
fi
BIN_PATH="${INSTALL_DIR}/${BINARY_NAME}"
SHORT_PATH="${INSTALL_DIR}/${SHORT_NAME}"
if [ -n "$SHARE_DIR" ]; then
	MAN_DIR="${SHARE_DIR}/man/man1"
	MANIFEST_DIR="${SHARE_DIR}/levelrail-cli"
	MANIFEST="${MANIFEST_DIR}/installed-files"
else
	MAN_DIR=""
	MANIFEST_DIR="$INSTALL_DIR"
	MANIFEST="${INSTALL_DIR}/.levelrail-cli-installed-files"
fi
HTTPS_ONLY="=https"
VERSION_FROM_MIRROR=0
VERIFY_MODE="${APP_INSTALL_VERIFY:-auto}"
COSIGN_IDENTITY_REGEXP="^https://github\\.com/${REPO}/\\.github/workflows/release\\.yml@refs/(tags/v.*|heads/main)\$"
COSIGN_OIDC_ISSUER="https://token.actions.githubusercontent.com"
# First release that publishes checksums.txt.sigstore.json (same cut as the release workflow's signing step).
SIGNED_FROM="${LEVELRAIL_SIGNED_FROM:-0.2.0}"

usage() {
	cat <<'EOF'
Usage: install-cli.sh [--force] [--no-completions] [--no-man] [--uninstall]
  --force           continue even if an existing levelrail-cli looks newer
  --no-completions  do not install shell completions
  --no-man          do not install man pages
  --uninstall       remove what an earlier run installed
EOF
}

FORCE=0
COMPLETIONS=1
MAN=1
UNINSTALL=0
for arg in "$@"; do
	case "$arg" in
	--force) FORCE=1 ;;
	--no-completions) COMPLETIONS=0 ;;
	--no-man) MAN=0 ;;
	--uninstall) UNINSTALL=1 ;;
	-h | --help)
		usage
		exit 0
		;;
	*) fatal "unknown argument: $arg" ;;
	esac
done

detect_platform() {
	os="$(uname -s)"
	case "$os" in
	Linux) GOOS="linux" ;;
	Darwin) GOOS="darwin" ;;
	MINGW* | MSYS* | CYGWIN*) fatal "this script is for Linux and macOS. On Windows run in PowerShell: irm https://github.com/glincker/levelrail/releases/latest/download/install-cli.ps1 | iex (or run this script from WSL)." ;;
	*) fatal "unsupported OS: ${os}" ;;
	esac
	arch="$(uname -m)"
	case "$arch" in
	x86_64 | amd64) GOARCH="amd64" ;;
	aarch64 | arm64) GOARCH="arm64" ;;
	*) fatal "unsupported architecture: ${arch}" ;;
	esac
}

github_api() {
	curl -fsSL --proto "$HTTPS_ONLY" --tlsv1.2 --connect-timeout 10 --max-time 30 \
		-H "Accept: application/vnd.github+json" "https://api.github.com/repos/${REPO}/$1" 2>/dev/null
}

# Same shape as install.sh's list_releases/resolve_version: picks the
# newest release on the channel that actually ships this platform's CLI
# asset, skipping releases with no assets yet.
list_releases() {
	github_api "releases?per_page=30" | awk -v asset="\"name\": \"$1\"" '
		/"tag_name":/ {
			if (tag != "" && index(tag, "/") == 0) print tag, pre, has, created
			tag = $0; sub(/.*"tag_name": *"/, "", tag); sub(/".*/, "", tag)
			pre = "false"; has = 0; created = ""
		}
		/"prerelease": *true/ { pre = "true" }
		/"created_at":/ && created == "" {
			created = $0
			sub(/.*"created_at": *"/, "", created); sub(/".*/, "", created)
		}
		index($0, asset) { has = 1 }
		END { if (tag != "" && index(tag, "/") == 0) print tag, pre, has, created }' | sort -k4,4r
}

resolve_version() {
	if [ -n "${LEVELRAIL_VERSION:-}" ]; then
		VERSION="$LEVELRAIL_VERSION"
		return
	fi
	if [ -n "${LEVELRAIL_RELEASE_BASE_URL:-}" ]; then
		# A mirror publishes its newest tag at <base>/latest, no GitHub API needed.
		mirror_base="${LEVELRAIL_RELEASE_BASE_URL%/}"
		mirror_proto="$HTTPS_ONLY"
		case "$mirror_base" in
		https://*) ;;
		http://*)
			[ "${LEVELRAIL_INSECURE_MIRROR:-}" = "1" ] || fatal "LEVELRAIL_RELEASE_BASE_URL must be https (LEVELRAIL_INSECURE_MIRROR=1 allows http for tests)"
			mirror_proto="=http"
			;;
		*) fatal "LEVELRAIL_RELEASE_BASE_URL must start with https://" ;;
		esac
		VERSION="$(curl -fsSL --proto "$mirror_proto" --tlsv1.2 --connect-timeout 10 --max-time 30 "${mirror_base}/latest" 2>/dev/null | head -n 1 | tr -d ' \t\r' || true)"
		[ -n "$VERSION" ] || fatal "could not read the latest version from ${mirror_base}/latest. Set LEVELRAIL_VERSION=vX.Y.Z to pin one."
		case "$VERSION" in
		*[!A-Za-z0-9._+-]*) fatal "${mirror_base}/latest returned something that is not a version tag" ;;
		esac
		VERSION_FROM_MIRROR=1
		return
	fi
	channel="${LEVELRAIL_CHANNEL:-}"
	case "$channel" in
	"" | stable | beta) ;;
	*) fatal "LEVELRAIL_CHANNEL must be stable or beta, got: $channel" ;;
	esac
	asset="${BINARY_NAME}-${GOOS}-${GOARCH}"
	releases="$(list_releases "$asset" || true)"
	[ -n "$releases" ] || fatal "could not list releases from GitHub. Set LEVELRAIL_VERSION=vX.Y.Z to pin one."

	newest_stable="$(printf '%s\n' "$releases" | awk '$2 == "false" { print $1; exit }')"
	stable="$(printf '%s\n' "$releases" | awk '$2 == "false" && $3 == 1 { print $1; exit }')"
	newest_any="$(printf '%s\n' "$releases" | awk '{ print $1; exit }')"
	any="$(printf '%s\n' "$releases" | awk '$3 == 1 { print $1; exit }')"

	case "$channel" in
	stable)
		VERSION="$stable"
		newest="$newest_stable"
		;;
	beta)
		VERSION="$any"
		newest="$newest_any"
		;;
	*)
		VERSION="$stable"
		newest="$newest_stable"
		if [ -z "$VERSION" ]; then
			VERSION="$any"
			newest="$newest_any"
			[ -z "$VERSION" ] || log "No stable release with a ${asset} binary yet, using pre-release ${VERSION}."
		fi
		;;
	esac
	[ -n "$VERSION" ] || fatal "no ${channel:-published} release ships ${asset}. Set LEVELRAIL_VERSION=vX.Y.Z to pin one."
	if [ -n "$newest" ] && [ "$newest" != "$VERSION" ]; then
		warn "${newest} has no ${asset} binary, installing ${VERSION} instead"
	fi
}

# Same cosign keyless check install.sh runs, over the same checksums.txt
# a release publishes: the CLI binaries are checksummed and signed
# alongside the server binary by the one release workflow, nothing extra
# to set up here.
version_core() {
	vc="${1#v}"
	printf '%s' "${vc%%[-+]*}"
}

# True for a plain x.y.z at or above SIGNED_FROM, or any tag a mirror chose. A
# custom tag the user pinned keeps the lenient path.
release_is_signed_era() {
	[ "$VERSION_FROM_MIRROR" -eq 0 ] || return 0
	core="$(version_core "$1")"
	full="${1#v}"
	full="${full%%+*}"
	pre=0
	[ "$core" = "$full" ] || pre=1
	case "$core" in
	[0-9]*.[0-9]*.[0-9]*) ;;
	*) return 1 ;;
	esac
	awk -v a="$core" -v b="$(version_core "$SIGNED_FROM")" -v pre="$pre" 'BEGIN {
		split(a, x, "."); split(b, y, ".")
		for (i = 1; i <= 3; i++) {
			if (x[i] + 0 > y[i] + 0) exit 0
			if (x[i] + 0 < y[i] + 0) exit 1
		}
		exit pre
	}'
}

# Mirrors on hosts without cosign keep working, but say the signature went unchecked.
mirror_without_cosign() {
	[ -n "${LEVELRAIL_RELEASE_BASE_URL:-}" ] && ! command -v cosign >/dev/null 2>&1
}

warn_mirror_unverified() {
	warn "the release signature was NOT verified: cosign is not installed and ${VERSION} comes from a mirror, so only the SHA-256 checksum is checked. Install cosign to verify it."
}

verify_signature() {
	sums="$1"
	base_url="$2"
	proto="$3"
	if [ "$VERIFY_MODE" = "off" ]; then
		warn "UNSAFE: APP_INSTALL_VERIFY=off, the release signature is NOT verified"
		return 0
	fi
	if ! command -v cosign >/dev/null 2>&1; then
		[ "$VERIFY_MODE" != "require" ] || fatal "APP_INSTALL_VERIFY=require but cosign is not installed. Install it from https://docs.sigstore.dev/cosign/system_config/installation/ or unset APP_INSTALL_VERIFY."
	fi
	bundle="${sums}.sigstore.json"
	if ! curl -fsSL --proto "$proto" --tlsv1.2 --connect-timeout 10 --max-time 60 -o "$bundle" "${base_url}/checksums.txt.sigstore.json" 2>/dev/null; then
		[ "$VERIFY_MODE" != "require" ] || fatal "APP_INSTALL_VERIFY=require but ${VERSION} publishes no checksums.txt.sigstore.json"
		if mirror_without_cosign; then
			warn_mirror_unverified
			return 0
		fi
		if release_is_signed_era "$VERSION"; then
			if [ "${LEVELRAIL_UNSAFE_INSTALL_WITHOUT_SIGNATURE:-}" = "1" ]; then
				warn "UNSAFE: LEVELRAIL_UNSAFE_INSTALL_WITHOUT_SIGNATURE=1, ${VERSION} should publish checksums.txt.sigstore.json but it could not be fetched. Installing on the checksum alone, the release signature was NOT verified."
				return 0
			fi
			fatal "${VERSION} should publish checksums.txt.sigstore.json but it could not be fetched, so the signature cannot be checked. Retry, add the file to your mirror, pick another release with LEVELRAIL_VERSION, or override with APP_INSTALL_VERIFY=off."
		fi
		warn "${VERSION} publishes no signature for checksums.txt, verifying the SHA-256 checksum only"
		return 0
	fi
	if mirror_without_cosign; then
		warn_mirror_unverified
		return 0
	fi
	if ! command -v cosign >/dev/null 2>&1; then
		log "cosign not found: verifying the SHA-256 checksum only (install cosign to also verify the release signature)."
		return 0
	fi
	cosign verify-blob --bundle "$bundle" \
		--certificate-identity-regexp "$COSIGN_IDENTITY_REGEXP" \
		--certificate-oidc-issuer "$COSIGN_OIDC_ISSUER" "$sums" >/dev/null 2>&1 ||
		fatal "cosign signature verification of checksums.txt failed for ${VERSION}, refusing to install"
	log "Signature verified (cosign, keyless)."
}

checksum_unavailable() {
	if [ "$VERIFY_MODE" = "require" ]; then
		fatal "$1, and APP_INSTALL_VERIFY=require does not allow an unverified install"
	fi
	if [ "${LEVELRAIL_UNSAFE_INSTALL_WITHOUT_CHECKSUM:-}" = "1" ]; then
		warn "UNSAFE: $1. LEVELRAIL_UNSAFE_INSTALL_WITHOUT_CHECKSUM=1 is set, so the binary is installed WITHOUT any verification."
		return 0
	fi
	fatal "$1, refusing to install an unverified binary. Pick another release with LEVELRAIL_VERSION."
}

fetch_binary() {
	dest="$1"
	if [ -n "${LEVELRAIL_BINARY_FILE:-}" ]; then
		[ -f "$LEVELRAIL_BINARY_FILE" ] || fatal "LEVELRAIL_BINARY_FILE not found: $LEVELRAIL_BINARY_FILE"
		log "Using local binary ${LEVELRAIL_BINARY_FILE}."
		cp "$LEVELRAIL_BINARY_FILE" "$dest"
		VERSION="${LEVELRAIL_VERSION:-local build}"
		return
	fi

	resolve_version
	asset="${BINARY_NAME}-${GOOS}-${GOARCH}"
	base_url="${LEVELRAIL_RELEASE_BASE_URL:-https://github.com/${REPO}/releases/download/${VERSION}}"
	base_url="${base_url%/}"
	proto="$HTTPS_ONLY"
	case "$base_url" in
	https://*) ;;
	http://*)
		[ "${LEVELRAIL_INSECURE_MIRROR:-}" = "1" ] || fatal "LEVELRAIL_RELEASE_BASE_URL must be https (LEVELRAIL_INSECURE_MIRROR=1 allows http for tests)"
		proto="=http"
		;;
	*) fatal "LEVELRAIL_RELEASE_BASE_URL must start with https://" ;;
	esac
	# A mirror uses the documented <base>/<tag>/<asset> layout; a flat <base>/<asset> still works.
	if [ -n "${LEVELRAIL_RELEASE_BASE_URL:-}" ] &&
		curl -fsSL --proto "$proto" --tlsv1.2 --connect-timeout 10 --max-time 60 -o /dev/null "${base_url}/${VERSION}/checksums.txt" 2>/dev/null; then
		base_url="${base_url}/${VERSION}"
	fi
	log "Downloading ${asset} ${VERSION}..."
	curl -fsSL --proto "$proto" --tlsv1.2 --connect-timeout 10 --max-time 120 -o "$dest" "${base_url}/${asset}" ||
		fatal "download failed: ${base_url}/${asset}. The release may not ship this binary; pick another with LEVELRAIL_VERSION."

	sums="${dest}.checksums"
	if curl -fsSL --proto "$proto" --tlsv1.2 --connect-timeout 10 --max-time 60 -o "$sums" "${base_url}/checksums.txt" 2>/dev/null; then
		verify_signature "$sums" "$base_url" "$proto"
		expected="$(grep " ${asset}\$" "$sums" | awk '{ print $1 }')"
		if [ -n "$expected" ]; then
			actual="$(sha256sum "$dest" 2>/dev/null | awk '{ print $1 }')"
			[ -n "$actual" ] || actual="$(shasum -a 256 "$dest" | awk '{ print $1 }')"
			[ "$expected" = "$actual" ] || fatal "checksum mismatch for ${asset}: expected ${expected}, got ${actual}"
			log "Checksum verified."
		else
			checksum_unavailable "${asset} is not listed in checksums.txt for ${VERSION}"
		fi
	else
		checksum_unavailable "no checksums.txt published for ${VERSION}"
	fi
}

# Picks the profile file and the exact line for the user's login shell.
# Prints by default; only writes when LEVELRAIL_MODIFY_PATH=1.
suggest_path() {
	shell_name="$(basename "${SHELL:-sh}")"
	line="export PATH=\"${INSTALL_DIR}:\$PATH\""
	if [ -z "${HOME:-}" ]; then
		warn "${INSTALL_DIR} is not on your PATH and HOME is not set. Add this line to your shell profile:"
		log "  ${line}"
		return
	fi
	case "$shell_name" in
	zsh)
		profile="${ZDOTDIR:-$HOME}/.zshrc"
		;;
	bash)
		# macOS terminals start login shells, which read .bash_profile and not .bashrc.
		if [ "${GOOS:-}" = "darwin" ]; then
			profile="${HOME}/.bash_profile"
		else
			profile="${HOME}/.bashrc"
		fi
		;;
	fish)
		profile="${HOME}/.config/fish/config.fish"
		line="fish_add_path \"${INSTALL_DIR}\""
		;;
	*)
		profile="${HOME}/.profile"
		;;
	esac

	if [ "${LEVELRAIL_MODIFY_PATH:-}" = "1" ]; then
		if [ -f "$profile" ] && grep -qF -- "$line" "$profile"; then
			log "${profile} already puts ${INSTALL_DIR} on PATH. Open a new terminal."
			return
		fi
		mkdir -p "$(dirname "$profile")"
		printf '\n# Added by the levelrail-cli installer\n%s\n' "$line" >>"$profile"
		log "Added ${INSTALL_DIR} to PATH in ${profile}. Open a new terminal or run: ${line}"
		return
	fi
	warn "${INSTALL_DIR} is not on your PATH. Add this line to ${profile}:"
	log "  ${line}"
	log "Or re-run with LEVELRAIL_MODIFY_PATH=1 to have the installer add it."
}

# Paths this run wrote, one per line, so an upgrade or --uninstall removes
# exactly what we put there and nothing else.
record() { printf '%s\n' "$1" >>"$NEW_MANIFEST"; }

# Physical path of a directory, empty when it does not exist.
phys() { (cd "$1" 2>/dev/null && pwd -P) || true; }

dir_within() {
	[ -n "$2" ] || return 1
	dw_root="$(phys "$2")"
	[ -n "$dw_root" ] || return 1
	case "$1" in
	"$dw_root" | "$dw_root"/*) return 0 ;;
	esac
	return 1
}

# A record entry is deleted only when it is absolute, free of dot segments and
# its parent directory really sits under a dir this installer owns.
path_is_ours() {
	case "$1" in
	/*) ;;
	*) return 1 ;;
	esac
	case "$1" in
	*/../* | */./* | */.. | */.) return 1 ;;
	esac
	po_parent="$(phys "$(dirname "$1")")"
	[ -n "$po_parent" ] || return 1
	dir_within "$po_parent" "$INSTALL_DIR" && return 0
	dir_within "$po_parent" "$SHARE_DIR" && return 0
	dir_within "$po_parent" "$FISH_USER_DIR"
}

# As root a dir is only used when root owns it and nobody else can write it, so a planted
# file or symlink cannot be swapped in while root installs.
root_dir_safe() {
	[ "$(id -u)" -eq 0 ] || return 0
	[ -d "$1" ] || return 0
	rd_mode=""
	rd_uid=""
	read -r rd_mode _ rd_uid _ <<EOF
$(ls -ldn "$1")
EOF
	case "$rd_mode" in
	?????w* | ????????w*)
		warn "refusing ${1}: it is writable by group or others"
		return 1
		;;
	esac
	[ "$rd_uid" = "0" ] || {
		warn "refusing ${1}: it is not owned by root"
		return 1
	}
	return 0
}

# As root the record is only believed when root owns it and nobody else can write it.
manifest_trusted() {
	[ -e "$MANIFEST" ] || [ -L "$MANIFEST" ] || return 1
	if [ -L "$MANIFEST" ] || [ ! -f "$MANIFEST" ]; then
		warn "ignoring ${MANIFEST}: it is not a regular file"
		return 1
	fi
	[ "$(id -u)" -eq 0 ] || return 0
	root_dir_safe "$MANIFEST_DIR" || return 1
	mt_mode=""
	mt_uid=""
	read -r mt_mode _ mt_uid _ <<EOF
$(ls -ldn "$MANIFEST")
EOF
	case "$mt_mode" in
	?????w* | ????????w*)
		warn "ignoring ${MANIFEST}: it is writable by group or others"
		return 1
		;;
	esac
	[ "$mt_uid" = "0" ] || {
		warn "ignoring ${MANIFEST}: it is not owned by root"
		return 1
	}
	return 0
}

# Removes entries of record $1 that are not listed in record $2 (may be empty).
remove_entries() {
	while IFS= read -r f; do
		[ -n "$f" ] || continue
		if ! path_is_ours "$f"; then
			warn "ignoring unsafe install record entry: $f"
			continue
		fi
		if [ -n "${2:-}" ] && grep -Fxq -- "$f" "$2"; then
			continue
		fi
		if [ "$f" = "$SHORT_PATH" ] && [ -L "$f" ] && ! short_link_is_ours; then
			continue
		fi
		rm -f -- "$f"
	done <"$1"
}

# Stages SRC next to DEST with a unique name, sets the mode, then renames it
# over DEST, so a file or symlink already at DEST is replaced, never written through.
put_file() {
	[ ! -d "$2" ] || return 1
	pf_tmp="$(mktemp "$(dirname "$2")/.levelrail-cli.XXXXXX" 2>/dev/null)" || return 1
	if cp "$1" "$pf_tmp" 2>/dev/null && chmod "$3" "$pf_tmp" 2>/dev/null && mv -f "$pf_tmp" "$2" 2>/dev/null; then
		return 0
	fi
	rm -f "$pf_tmp"
	return 1
}

need_writable() {
	d="$1"
	while [ ! -d "$d" ]; do d="$(dirname "$d")"; done
	[ -w "$d" ] || fatal "cannot write to ${d}. Re-run with sudo for a system dir, or pick a user dir: PREFIX=\$HOME/.local sh install-cli.sh"
}

# lrail counts as ours only when it is a link to levelrail-cli.
short_link_is_ours() {
	sl_target="$(readlink "$SHORT_PATH" 2>/dev/null || true)"
	case "$sl_target" in
	"$BINARY_NAME" | "$BIN_PATH") return 0 ;;
	esac
	return 1
}

uninstall() {
	if manifest_trusted; then
		remove_entries "$MANIFEST" ""
		rm -f -- "$MANIFEST"
		[ -z "$SHARE_DIR" ] || rmdir "$MANIFEST_DIR" 2>/dev/null || true
		rm -f -- "$BIN_PATH"
		log "Removed ${BINARY_NAME}, ${SHORT_NAME}, completions and man pages from ${INSTALL_DIR} and ${SHARE_DIR:-its own dir}."
		log "Your saved login stays in your config dir; delete it by hand if you want it gone."
		return
	fi
	rm -f -- "$BIN_PATH"
	if [ -L "$SHORT_PATH" ]; then
		if short_link_is_ours; then
			rm -f -- "$SHORT_PATH"
		else
			warn "${SHORT_PATH} is a link this installer did not create, leaving it alone"
		fi
	fi
	log "Removed ${BIN_PATH} (no usable install record found, completions and man pages left alone)."
}

# lrail is a symlink to levelrail-cli. A file or link we did not create is left alone.
link_short_name() {
	if [ -L "$SHORT_PATH" ]; then
		if ! short_link_is_ours; then
			warn "${SHORT_PATH} is a link this installer did not create, leaving it alone and skipping the lrail completions"
			return 0
		fi
	elif [ -e "$SHORT_PATH" ]; then
		warn "${SHORT_PATH} already exists and is not a link, leaving it alone and skipping the lrail completions"
		return 0
	fi
	if ln -sfn "$BINARY_NAME" "$SHORT_PATH" 2>/dev/null; then
		LINK_OK=1
		record "$SHORT_PATH"
	else
		warn "could not create ${SHORT_PATH}. ${BINARY_NAME} still works."
	fi
}

# The CLI prints completions for the name it was started as, so the symlink
# gives the lrail variant. An older release without the command is skipped.
install_completions() {
	if [ -n "$FISH_USER_DIR" ]; then
		fish_dir="$FISH_USER_DIR"
	else
		fish_dir="${SHARE_DIR}/fish/vendor_completions.d"
	fi
	bash_dir="${SHARE_DIR}/bash-completion/completions"
	zsh_dir="${SHARE_DIR}/zsh/site-functions"
	if ! mkdir -p "$bash_dir" "$zsh_dir" "$fish_dir" 2>/dev/null; then
		warn "could not create the completion directories under ${SHARE_DIR}, skipping completions"
		return 0
	fi
	comp_bad=0
	for name in "$BINARY_NAME" "$SHORT_NAME"; do
		if [ "$name" = "$SHORT_NAME" ] && [ "$LINK_OK" -ne 1 ]; then
			continue
		fi
		for sh in bash zsh fish; do
			case "$sh" in
			bash) out="${bash_dir}/${name}" ;;
			zsh) out="${zsh_dir}/_${name}" ;;
			fish) out="${fish_dir}/${name}.fish" ;;
			esac
			gen="${tmp_dir}/completion.${name}.${sh}"
			if "${INSTALL_DIR}/${name}" completion "$sh" >"$gen" 2>/dev/null && [ -s "$gen" ]; then
				if put_file "$gen" "$out" 0644; then
					record "$out"
				else
					comp_bad=1
					warn "could not write ${out}, skipping it"
				fi
			else
				warn "this release has no ${sh} completion, skipping it"
				return 0
			fi
		done
	done
	[ "$comp_bad" -eq 1 ] || COMPLETIONS_DONE=1
}

write_overview_page() {
	dir="$1"
	# A generated lrail.1 shipped in the archive wins over the fallback page.
	[ -f "$dir/lrail.1" ] && return 0
	{
		printf '.TH LRAIL 1 "" "levelrail-cli"\n.SH NAME\nlrail, levelrail-cli \\- command line client for Levelrail\n'
		printf '.SH SYNOPSIS\n.B lrail\n.I command\n[options]\n'
		printf '.SH DESCRIPTION\nlrail is the short name of levelrail-cli. Each command group has its own page.\n'
		printf '.SH SEE ALSO\n'
		first=1
		for f in "$dir"/levelrail-cli-*.1; do
			[ -f "$f" ] || continue
			b="$(basename "$f" .1)"
			if [ "$first" -eq 1 ]; then first=0; else printf ',\n'; fi
			printf '.BR %s (1)' "$b"
		done
		printf '\n'
	} >"$dir/lrail.1"
	cp "$dir/lrail.1" "$dir/levelrail-cli.1"
}

install_man() {
	mdir="${tmp_dir}/man"
	mkdir -p "$mdir"
	if ! "$BIN_PATH" docs --format man --out-dir "$mdir" >/dev/null 2>&1; then
		warn "this release cannot generate man pages, skipping them"
		return 0
	fi
	write_overview_page "$mdir"
	if ! mkdir -p "$MAN_DIR" 2>/dev/null; then
		warn "could not create ${MAN_DIR}, skipping man pages"
		return 0
	fi
	man_bad=0
	for f in "$mdir"/*.1; do
		[ -f "$f" ] || continue
		dest="${MAN_DIR}/$(basename "$f")"
		if put_file "$f" "$dest" 0644; then
			record "$dest"
		else
			man_bad=1
			warn "could not write ${dest}, skipping it"
		fi
	done
	[ "$man_bad" -eq 1 ] || MAN_DONE=1
}

# Writes the new record in place atomically. Returns 1 when it could not, so
# the caller keeps the old record's entries instead of deleting them.
write_record() {
	if ! mkdir -p "$MANIFEST_DIR" 2>/dev/null; then
		warn "could not create ${MANIFEST_DIR}, so no install record was written (--uninstall will only remove ${BIN_PATH})"
		return 1
	fi
	root_dir_safe "$MANIFEST_DIR" || return 1
	[ ! -d "$MANIFEST" ] || return 1
	wr_tmp="$(mktemp "${MANIFEST_DIR}/.installed-files.XXXXXX" 2>/dev/null)" || {
		warn "could not write the install record in ${MANIFEST_DIR}"
		return 1
	}
	if cat "$NEW_MANIFEST" >"$wr_tmp" && chmod 0644 "$wr_tmp" && mv -f "$wr_tmp" "$MANIFEST"; then
		return 0
	fi
	rm -f "$wr_tmp"
	warn "could not write the install record in ${MANIFEST_DIR}"
	return 1
}

main() {
	detect_platform
	if [ "$UNINSTALL" -eq 1 ]; then
		uninstall
		return
	fi
	tmp_dir="$(mktemp -d)" || fatal "could not create a temporary directory"
	stage=""
	trap 'rm -rf "$tmp_dir"; [ -z "$stage" ] || rm -f "$stage"' EXIT
	tmp_bin="${tmp_dir}/${BINARY_NAME}"
	NEW_MANIFEST="${tmp_dir}/manifest"
	OLD_MANIFEST="${tmp_dir}/old-manifest"
	: >"$NEW_MANIFEST"
	COMPLETIONS_DONE=0
	MAN_DONE=0
	LINK_OK=0
	HAVE_OLD=0
	if [ -z "$SHARE_DIR" ]; then
		if [ "$COMPLETIONS" -eq 1 ] || [ "$MAN" -eq 1 ]; then
			log "Custom install dir without PREFIX: skipping shell completions and man pages. Set PREFIX=/abs/path to install them under PREFIX/share."
		fi
		COMPLETIONS=0
		MAN=0
	fi

	if [ -x "$BIN_PATH" ] && [ "$FORCE" -eq 0 ] && [ -z "${LEVELRAIL_VERSION:-}" ] && [ -z "${LEVELRAIL_BINARY_FILE:-}" ]; then
		current="$("$BIN_PATH" version 2>/dev/null | head -1 || true)"
		[ -z "$current" ] || log "Found existing ${BIN_PATH} (${current}), upgrading..."
	fi

	fetch_binary "$tmp_bin"
	need_writable "$INSTALL_DIR"
	[ "$COMPLETIONS" -eq 0 ] && [ "$MAN" -eq 0 ] || need_writable "$SHARE_DIR"
	mkdir -p "$INSTALL_DIR" || fatal "could not create ${INSTALL_DIR}"
	root_dir_safe "$INSTALL_DIR" || fatal "refusing to install as root into ${INSTALL_DIR}. Re-run without sudo (PREFIX=\$HOME/.local sh install-cli.sh), or pick a root-owned directory that group and others cannot write"
	[ ! -d "$BIN_PATH" ] || fatal "${BIN_PATH} is a directory"
	# Keep a private copy of the old record: it is consulted only after the new one is in place.
	if manifest_trusted && cp "$MANIFEST" "$OLD_MANIFEST" 2>/dev/null; then
		HAVE_OLD=1
	fi

	# Same filesystem as the target, so the final mv is an atomic rename and the old binary stays until then.
	stage="$(mktemp "${INSTALL_DIR}/.levelrail-cli.new.XXXXXX" 2>/dev/null)" || fatal "could not stage ${BIN_PATH}; the previous install, if any, is untouched"
	if ! { cp "$tmp_bin" "$stage" && chmod 0755 "$stage" && mv -f "$stage" "$BIN_PATH"; }; then
		fatal "could not install ${BIN_PATH}; the previous install, if any, is untouched"
	fi
	stage=""
	record "$BIN_PATH"
	log "Installed ${BIN_PATH} (${VERSION})."
	link_short_name
	[ "$COMPLETIONS" -eq 0 ] || install_completions
	[ "$MAN" -eq 0 ] || install_man
	if write_record && [ "$HAVE_OLD" -eq 1 ]; then
		remove_entries "$OLD_MANIFEST" "$NEW_MANIFEST"
	fi

	case ":$PATH:" in
	*":${INSTALL_DIR}:"*) ;;
	*) suggest_path ;;
	esac

	log ""
	[ "$COMPLETIONS_DONE" -eq 0 ] || log "Shell completions installed. Open a new terminal to use them (zsh: ${SHARE_DIR}/zsh/site-functions must be in your fpath)."
	[ "$MAN_DONE" -eq 0 ] || log "Man pages installed: man lrail"
	log "Next: log in (the dashboard's Connect your CLI card prints this line; add --profile NAME for a second server)."
	log "  ${SHORT_NAME} login --api-url https://your-dashboard-domain --code <XXXX-XXXX>"
	log "Then check your setup: ${SHORT_NAME} doctor. Remove everything with: sh install-cli.sh --uninstall"
}

main
