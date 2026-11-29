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
#   LEVELRAIL_CLI_INSTALL_DIR  where the binary goes (default: /usr/local/bin
#                            as root, otherwise $HOME/.local/bin, no root needed)
#   LEVELRAIL_BINARY_FILE    install this local binary instead of downloading
#   LEVELRAIL_SKIP_CHECKSUM=1  install even when checksums.txt is missing or
#                            does not list the binary (unverified; opt-out only)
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
USER_DEFAULT=0
if [ -n "${LEVELRAIL_CLI_INSTALL_DIR:-}" ]; then
	INSTALL_DIR="$LEVELRAIL_CLI_INSTALL_DIR"
elif [ -n "${PREFIX:-}" ]; then
	INSTALL_DIR="${PREFIX%/}/bin"
elif [ "$(id -u)" -eq 0 ]; then
	INSTALL_DIR="/usr/local/bin"
else
	INSTALL_DIR="${HOME}/.local/bin"
	USER_DEFAULT=1
fi
if [ -n "${PREFIX:-}" ]; then
	SHARE_DIR="${PREFIX%/}/share"
else
	SHARE_DIR="$(dirname "$INSTALL_DIR")/share"
fi
BIN_PATH="${INSTALL_DIR}/${BINARY_NAME}"
SHORT_PATH="${INSTALL_DIR}/${SHORT_NAME}"
MAN_DIR="${SHARE_DIR}/man/man1"
MANIFEST_DIR="${SHARE_DIR}/levelrail-cli"
MANIFEST="${MANIFEST_DIR}/installed-files"
HTTPS_ONLY="=https"
VERIFY_MODE="${APP_INSTALL_VERIFY:-auto}"
COSIGN_IDENTITY_REGEXP="https://github.com/${REPO}/\\.github/workflows/release\\.yml@.*"
COSIGN_OIDC_ISSUER="https://token.actions.githubusercontent.com"

log() { printf '%s\n' "$*"; }
warn() { printf 'warning: %s\n' "$*" >&2; }
fatal() {
	printf 'error: %s\n' "$*" >&2
	exit 1
}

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
verify_signature() {
	sums="$1"
	base_url="$2"
	proto="$3"
	[ "$VERIFY_MODE" != "off" ] || return 0
	if ! command -v cosign >/dev/null 2>&1; then
		[ "$VERIFY_MODE" != "require" ] || fatal "APP_INSTALL_VERIFY=require but cosign is not installed. Install it from https://docs.sigstore.dev/cosign/system_config/installation/ or unset APP_INSTALL_VERIFY."
		log "cosign not found: verifying the SHA-256 checksum only (install cosign to also verify the release signature)."
		return 0
	fi
	bundle="${sums}.sigstore.json"
	if ! curl -fsSL --proto "$proto" --tlsv1.2 --connect-timeout 10 --max-time 60 -o "$bundle" "${base_url}/checksums.txt.sigstore.json" 2>/dev/null; then
		[ "$VERIFY_MODE" != "require" ] || fatal "APP_INSTALL_VERIFY=require but ${VERSION} publishes no checksums.txt.sigstore.json"
		warn "${VERSION} publishes no signature for checksums.txt, verifying the SHA-256 checksum only"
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
	if [ "${LEVELRAIL_SKIP_CHECKSUM:-}" = "1" ]; then
		warn "$1, skipping verification because LEVELRAIL_SKIP_CHECKSUM=1"
		return 0
	fi
	fatal "$1, refusing to install an unverified binary. Pick another release with LEVELRAIL_VERSION, or set LEVELRAIL_SKIP_CHECKSUM=1 to install without verification."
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
	proto="$HTTPS_ONLY"
	case "$base_url" in
	https://*) ;;
	http://*)
		[ "${LEVELRAIL_INSECURE_MIRROR:-}" = "1" ] || fatal "LEVELRAIL_RELEASE_BASE_URL must be https (LEVELRAIL_INSECURE_MIRROR=1 allows http for tests)"
		proto="=http"
		;;
	*) fatal "LEVELRAIL_RELEASE_BASE_URL must start with https://" ;;
	esac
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
	case "$shell_name" in
	zsh)
		profile="${ZDOTDIR:-$HOME}/.zshrc"
		line="export PATH=\"${INSTALL_DIR}:\$PATH\""
		;;
	bash)
		# macOS terminals start login shells, which read .bash_profile and not .bashrc.
		if [ "${GOOS:-}" = "darwin" ]; then
			profile="${HOME}/.bash_profile"
		else
			profile="${HOME}/.bashrc"
		fi
		line="export PATH=\"${INSTALL_DIR}:\$PATH\""
		;;
	fish)
		profile="${HOME}/.config/fish/config.fish"
		line="fish_add_path \"${INSTALL_DIR}\""
		;;
	*)
		profile="${HOME}/.profile"
		line="export PATH=\"${INSTALL_DIR}:\$PATH\""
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

path_is_ours() {
	case "$1" in
	"${INSTALL_DIR}/"* | "${SHARE_DIR}/"* | "${HOME}/.config/fish/completions/"*) return 0 ;;
	*) return 1 ;;
	esac
}

remove_listed() {
	[ -f "$MANIFEST" ] || return 0
	while IFS= read -r f; do
		[ -n "$f" ] || continue
		path_is_ours "$f" || continue
		rm -f -- "$f"
	done <"$MANIFEST"
	rm -f -- "$MANIFEST"
	rmdir "$MANIFEST_DIR" 2>/dev/null || true
}

need_writable() {
	d="$1"
	while [ ! -d "$d" ]; do d="$(dirname "$d")"; done
	[ -w "$d" ] || fatal "cannot write to ${d}. Re-run with sudo for a system dir, or pick a user dir: PREFIX=\$HOME/.local sh install-cli.sh"
}

uninstall() {
	if [ ! -f "$MANIFEST" ]; then
		rm -f -- "$BIN_PATH"
		[ ! -L "$SHORT_PATH" ] || rm -f -- "$SHORT_PATH"
		log "Removed ${BIN_PATH} (no install record found, completions and man pages left alone)."
		return
	fi
	remove_listed
	rm -f -- "$BIN_PATH"
	log "Removed ${BINARY_NAME}, ${SHORT_NAME}, completions and man pages from ${INSTALL_DIR} and ${SHARE_DIR}."
	log "Your saved login stays in your config dir; delete it by hand if you want it gone."
}

# lrail is a symlink to levelrail-cli. A file we did not create is left alone.
link_short_name() {
	if [ -e "$SHORT_PATH" ] && [ ! -L "$SHORT_PATH" ]; then
		warn "${SHORT_PATH} already exists and is not a link, leaving it alone"
		return
	fi
	ln -sf "$BINARY_NAME" "$SHORT_PATH"
	record "$SHORT_PATH"
}

# The CLI prints completions for the name it was started as, so the symlink
# gives the lrail variant. An older release without the command is skipped.
install_completions() {
	if [ "$USER_DEFAULT" -eq 1 ]; then
		fish_dir="${HOME}/.config/fish/completions"
	else
		fish_dir="${SHARE_DIR}/fish/vendor_completions.d"
	fi
	bash_dir="${SHARE_DIR}/bash-completion/completions"
	zsh_dir="${SHARE_DIR}/zsh/site-functions"
	mkdir -p "$bash_dir" "$zsh_dir" "$fish_dir"
	for name in "$BINARY_NAME" "$SHORT_NAME"; do
		for sh in bash zsh fish; do
			case "$sh" in
			bash) out="${bash_dir}/${name}" ;;
			zsh) out="${zsh_dir}/_${name}" ;;
			fish) out="${fish_dir}/${name}.fish" ;;
			esac
			if "${INSTALL_DIR}/${name}" completion "$sh" >"${out}.tmp" 2>/dev/null && [ -s "${out}.tmp" ]; then
				mv "${out}.tmp" "$out"
				record "$out"
			else
				rm -f "${out}.tmp"
				warn "this release has no ${sh} completion, skipping it"
				return 0
			fi
		done
	done
	COMPLETIONS_DONE=1
}

write_overview_page() {
	dir="$1"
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
	mkdir -p "$MAN_DIR"
	for f in "$mdir"/*.1; do
		cp "$f" "${MAN_DIR}/$(basename "$f")"
		record "${MAN_DIR}/$(basename "$f")"
	done
	MAN_DONE=1
}

main() {
	detect_platform
	if [ "$UNINSTALL" -eq 1 ]; then
		uninstall
		return
	fi
	tmp_dir="$(mktemp -d)"
	trap 'rm -rf "$tmp_dir"' EXIT
	tmp_bin="${tmp_dir}/${BINARY_NAME}"
	NEW_MANIFEST="${tmp_dir}/manifest"
	: >"$NEW_MANIFEST"
	COMPLETIONS_DONE=0
	MAN_DONE=0

	if [ -x "$BIN_PATH" ] && [ "$FORCE" -eq 0 ] && [ -z "${LEVELRAIL_VERSION:-}" ] && [ -z "${LEVELRAIL_BINARY_FILE:-}" ]; then
		current="$("$BIN_PATH" version 2>/dev/null | head -1 || true)"
		[ -z "$current" ] || log "Found existing ${BIN_PATH} (${current}), upgrading..."
	fi

	fetch_binary "$tmp_bin"
	chmod +x "$tmp_bin"
	need_writable "$INSTALL_DIR"
	[ "$COMPLETIONS" -eq 0 ] && [ "$MAN" -eq 0 ] || need_writable "$SHARE_DIR"
	mkdir -p "$INSTALL_DIR"
	# Drop what an earlier run installed first, so an upgrade leaves no stale pages.
	remove_listed
	mv "$tmp_bin" "$BIN_PATH"
	record "$BIN_PATH"
	log "Installed ${BIN_PATH} (${VERSION})."
	link_short_name
	[ "$COMPLETIONS" -eq 0 ] || install_completions
	[ "$MAN" -eq 0 ] || install_man
	mkdir -p "$MANIFEST_DIR"
	mv "$NEW_MANIFEST" "$MANIFEST"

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
