#!/bin/sh
# Joins this server to a control plane as a node.
#   install-agent.sh --server HOST:9443 --ca-fingerprint FP --token-stdin [--name N] [--mesh]
#                    [--version vX.Y.Z] [--wait SECONDS] [--reenroll] [--dry-run]
#   install-agent.sh --uninstall [--dry-run]
# Mint the token and see the exact command with: levelrail-cli nodes add --name N
# The token is read from stdin or a file so it never shows up in the process list.
set -eu

REPO="glincker/levelrail"
AGENT="levelrail-agent"
BIN_PATH="${LEVELRAIL_AGENT_BIN:-/usr/local/bin/${AGENT}}"
# The unit name is separate from the release asset name so a second agent can run beside the first.
UNIT_NAME="${LEVELRAIL_AGENT_UNIT_NAME:-levelrail-agent}"
HTTPS_ONLY="=https"
PROTO="$HTTPS_ONLY"
VERIFY_MODE="${APP_INSTALL_VERIFY:-auto}"
COSIGN_IDENTITY_REGEXP="^https://github\\.com/${REPO}/\\.github/workflows/release\\.yml@refs/(tags/v.*|heads/main)\$"
COSIGN_OIDC_ISSUER="https://token.actions.githubusercontent.com"

SERVER=""
FINGERPRINT=""
NODE_NAME=""
MESH=0
VERSION="${LEVELRAIL_VERSION:-}"
WAIT="${LEVELRAIL_AGENT_WAIT:-60}"
TOKEN=""
TOKEN_FROM=""
DRY=0
UNINSTALL=0
PRINT_UNIT=0
REENROLL=0
# Set when an existing identity is kept and no new enrollment happens.
KEEP_IDENTITY=0
IDENTITY_ASIDE=""
ENV_BACKUP=""
# Set while a --reenroll must still be rolled back on exit.
REENROLL_PENDING=0
tmpbin=""
GOARCH=""

log() { printf '%s\n' "$*"; }
warn() { printf 'warning: %s\n' "$*" >&2; }
fatal() {
	printf 'error: %s\n' "$*" >&2
	exit 1
}
# act prints the action in dry-run mode and runs it otherwise.
act() {
	if [ "$DRY" -eq 1 ]; then
		log "[dry-run] $*"
	else
		"$@"
	fi
}

# logo:begin
# The rows must stay identical to markLines in internal/clistyle/logo.go (tested).
logo_row1='    ▟██▙'
logo_row2='  ▟██████▙'
logo_row3='▟██████████▙'

logo_wanted() {
	[ -t 1 ] || return 1
	case "${CI:-}" in '' | 0 | false) ;; *) return 1 ;; esac
	case "${LEVELRAIL_NO_BANNER:-}" in '' | 0) return 0 ;; esac
	return 1
}

# print_mark LABEL draws the three row mark with LABEL beside the middle row.
print_mark() {
	r1="$logo_row1" r2="$logo_row2" r3="$logo_row3"
	case "${LC_ALL:-${LC_CTYPE:-${LANG:-}}}" in
	*[Uu][Tt][Ff]8* | *[Uu][Tt][Ff]-8*) ascii=0 ;;
	*) ascii=1 ;;
	esac
	[ "${TERM:-}" != "linux" ] || ascii=1
	[ "$ascii" -eq 0 ] || { r1="    /##\\" r2="  /######\\" r3="/##########\\"; }
	c1="" c2="" off=""
	if [ -z "${NO_COLOR:-}" ] && [ "${TERM:-dumb}" != "dumb" ]; then
		esc="$(printf '\033')"
		c1="${esc}[96m" c2="${esc}[36m" off="${esc}[0m"
	fi
	printf '%s%s%s\n' "$c1" "$r1" "$off"
	printf '%s%s%s     %s\n' "$c2" "$r2" "$off" "$1"
	printf '%s%s%s\n' "$c2" "$r3" "$off"
}
# logo:end

usage() {
	cat <<USAGE
Usage: install-agent.sh --server HOST:PORT --token-stdin|--token-file FILE [options]
       install-agent.sh --uninstall

  --server ADDR          the control plane agent address, host:9443 (an https:// prefix is accepted)
  --ca-fingerprint FP    control plane CA fingerprint from the join command (pins the first connection)
  --token-stdin          read the single-use join token from stdin
  --token-file FILE      read the join token from FILE
  --token TOKEN          pass the token as an argument (visible in the process list, avoid)
  --name NAME            node name (lowercase letters, digits, dashes)
  --unit-name NAME       systemd unit, config and state name (default levelrail-agent, env LEVELRAIL_AGENT_UNIT_NAME)
  --mesh                 join the WireGuard mesh (APP_MESH_ENABLED=1, NET_ADMIN, /dev/net/tun)
  --version vX.Y.Z       release to install (default: newest published)
  --wait SECONDS         how long to wait for the agent to enroll (default 60)
  --reenroll             move this node's identity aside and enroll again with the given token
                         (needs --ca-fingerprint; identity and env are restored on failure)
  --dry-run              print every action and change nothing
                         (with --mesh, 51820/udp is opened in an active ufw or firewalld;
                         LEVELRAIL_OPEN_NODE_PORTS=0 skips it)
  --uninstall            remove the unit, binary and env file; Docker data is never touched
USAGE
}

need_value() { [ "$1" -ge 2 ] || fatal "$2 needs a value"; }

while [ $# -gt 0 ]; do
	case "$1" in
	--server) need_value $# "$1"; SERVER="$2"; shift ;;
	--ca-fingerprint) need_value $# "$1"; FINGERPRINT="$2"; shift ;;
	--name) need_value $# "$1"; NODE_NAME="$2"; shift ;;
	--version) need_value $# "$1"; VERSION="$2"; shift ;;
	--wait) need_value $# "$1"; WAIT="$2"; shift ;;
	--token-file) need_value $# "$1"; TOKEN_FROM="file:$2"; shift ;;
	--token-stdin) TOKEN_FROM="stdin" ;;
	--token) need_value $# "$1"; TOKEN="$2"; TOKEN_FROM="arg"; shift ;;
	--unit-name) need_value $# "$1"; UNIT_NAME="$2"; shift ;;
	--mesh) MESH=1 ;;
	--reenroll) REENROLL=1 ;;
	--dry-run) DRY=1 ;;
	--uninstall) UNINSTALL=1 ;;
	--print-unit) PRINT_UNIT=1 ;;
	-h | --help) usage; exit 0 ;;
	*) usage >&2; fatal "unknown option: $1" ;;
	esac
	shift
done

case "$UNIT_NAME" in
'' | *[!a-z0-9-]*) fatal "--unit-name must be lowercase letters, digits and dashes" ;;
esac
CONF_DIR="${LEVELRAIL_AGENT_CONF_DIR:-/etc/${UNIT_NAME}}"
ENV_FILE="${CONF_DIR}/agent.env"
UNIT_PATH="${LEVELRAIL_AGENT_UNIT:-/etc/systemd/system/${UNIT_NAME}.service}"
STATE_DIR="${LEVELRAIL_AGENT_STATE_DIR:-/var/lib/${UNIT_NAME}}"
FIREWALL_RECORD="${CONF_DIR}/firewall-rules"

case "$WAIT" in
'' | *[!0-9]*) fatal "--wait must be a number of seconds" ;;
esac
case "$NODE_NAME" in
*[!a-z0-9-]*) fatal "--name must be lowercase letters, digits and dashes" ;;
esac

unit_text() {
	cat <<UNIT
[Unit]
Description=Levelrail node agent
Documentation=https://docs.levelrail.com/multi-node-quickstart
After=network-online.target docker.service
Wants=network-online.target
Requires=docker.service

[Service]
# Root: the agent talks to /var/run/docker.sock and owns the host side of the mesh.
User=root
EnvironmentFile=${ENV_FILE}
Environment=APP_AGENT_IDENTITY_FILE=${STATE_DIR}/identity.json
# Creates the state directory (0700) for the node identity and certificates.
StateDirectory=${UNIT_NAME}
StateDirectoryMode=0700
ExecStart=${BIN_PATH}
# The agent keeps containers running while it is down, so always come back.
Restart=always
RestartSec=5
# Stops the agent or its children from gaining privileges through setuid binaries.
NoNewPrivileges=true
# The agent never reads home directories.
ProtectHome=true
# Blocks setuid/setgid file creation. Docker is unaffected: the daemon creates containers, not the agent.
RestrictSUIDSGID=true
# PrivateTmp is left off on purpose: bind mounts and build contexts staged under /tmp must stay visible to the Docker daemon.
UNIT
	if [ "$MESH" -eq 1 ]; then
		cat <<UNIT
# Mesh: lets the agent create and configure the WireGuard interface.
AmbientCapabilities=CAP_NET_ADMIN
# Mesh: the userspace WireGuard device is a TUN device.
DeviceAllow=/dev/net/tun rw
UNIT
	fi
	cat <<UNIT

[Install]
WantedBy=multi-user.target
UNIT
}

if [ "$PRINT_UNIT" -eq 1 ]; then
	unit_text
	exit 0
fi

# firewall:begin
# Same block in install.sh and install-agent.sh (tested). Never enables a firewall.
firewall_kind() {
	if command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -q '^Status: active'; then
		echo ufw
	elif command -v firewall-cmd >/dev/null 2>&1 && firewall-cmd --state >/dev/null 2>&1; then
		echo firewalld
	fi
}

# Returns 0 only when this call created the rule, 1 when it was already there.
firewall_add() {
	case "$1" in
	ufw)
		if ufw show added 2>/dev/null | grep -Eq "^ufw allow (${2}|${2%/*})( comment .*)?\$"; then return 1; fi
		ufw allow "$2" >/dev/null 2>&1 || return 2
		;;
	firewalld)
		if firewall-cmd --permanent --query-port="$2" >/dev/null 2>&1; then return 1; fi
		firewall-cmd --permanent --add-port="$2" >/dev/null 2>&1 || return 2
		# No reload: it would drop other runtime-only rules.
		firewall-cmd --add-port="$2" >/dev/null 2>&1 || warn "${2} applies after: firewall-cmd --reload"
		;;
	esac
}

# open_ports RECORD PORT/PROTO... records only the rules it added, for uninstall.
open_ports() {
	record="$1"
	shift
	if [ "${LEVELRAIL_OPEN_NODE_PORTS:-1}" = "0" ]; then
		log "LEVELRAIL_OPEN_NODE_PORTS=0: host firewall left alone."
	else
		kind="$(firewall_kind)"
		[ -n "$kind" ] || log "No active ufw or firewalld: no host firewall rule added."
		for spec in "$@"; do
			[ -n "$kind" ] || break
			rc=0
			firewall_add "$kind" "$spec" || rc=$?
			case "$rc" in
			0)
				log "Opened ${spec} in ${kind}."
				{ mkdir -p "${record%/*}" && printf '%s %s\n' "$kind" "$spec" >>"$record"; } ||
					warn "could not record the ${spec} rule, uninstall will leave it"
				;;
			1) log "${spec} is already allowed in ${kind}." ;;
			*) warn "could not open ${spec} in ${kind}, open it by hand" ;;
			esac
		done
	fi
	log "Note: cloud firewalls and security lists cannot be changed from this host. Allow inbound $* there too."
}

close_ports() {
	[ -f "$1" ] || return 0
	while read -r kind spec; do
		case "$spec" in '' | *[!0-9a-z/]*) continue ;; esac
		case "$kind" in
		ufw)
			if ufw delete allow "$spec" >/dev/null 2>&1 </dev/null; then
				log "Removed the ${spec} rule from ufw."
			else
				warn "could not remove ${spec} from ufw"
			fi
			;;
		firewalld)
			if firewall-cmd --permanent --remove-port="$spec" >/dev/null 2>&1; then
				firewall-cmd --remove-port="$spec" >/dev/null 2>&1 || true
				log "Removed the ${spec} rule from firewalld."
			else
				warn "could not remove ${spec} from firewalld"
			fi
			;;
		esac
	done <"$1"
	rm -f "$1"
}
# firewall:end

preflight_host() {
	[ "$DRY" -eq 0 ] || return 0
	[ "$(id -u)" -eq 0 ] || fatal "run as root. Fix: re-run with sudo."
	[ "$(uname -s)" = "Linux" ] || fatal "the agent runs on Linux only."
	command -v systemctl >/dev/null 2>&1 || fatal "systemd is required (systemctl not found). Fix: use a systemd-based distro, or run the agent container from the join command instead."
	[ -d /run/systemd/system ] || fatal "systemd is installed but not running as init. Fix: boot the host with systemd, or use the container join command."
	command -v curl >/dev/null 2>&1 || fatal "curl is required. Fix: install curl with your package manager and retry."
}

detect_arch() {
	case "$(uname -m)" in
	x86_64 | amd64) GOARCH="amd64" ;;
	aarch64 | arm64) GOARCH="arm64" ;;
	*) fatal "unsupported CPU $(uname -m): the agent ships for amd64 and arm64." ;;
	esac
}

# Same method as the control plane installer: the official convenience script.
ensure_docker() {
	if ! command -v docker >/dev/null 2>&1; then
		log "Installing Docker via get.docker.com..."
		if [ "$DRY" -eq 1 ]; then
			log "[dry-run] curl -fsSL https://get.docker.com | sh"
		else
			curl -fsSL --proto "$HTTPS_ONLY" --tlsv1.2 --connect-timeout 10 --max-time 120 https://get.docker.com | sh ||
				fatal "Docker install failed. Fix: install Docker manually (https://docs.docker.com/engine/install/) and re-run."
		fi
	fi
	act systemctl enable --now docker
}

read_token() {
	case "$TOKEN_FROM" in
	stdin) TOKEN="$(cat)" ;;
	file:*)
		f="${TOKEN_FROM#file:}"
		[ -r "$f" ] || fatal "cannot read the token file: $f"
		TOKEN="$(cat "$f")"
		;;
	arg) warn "--token puts the token in the process list; prefer --token-stdin or --token-file" ;;
	esac
	TOKEN="$(printf '%s' "$TOKEN" | tr -d ' \t\r\n')"
	case "$TOKEN" in
	*[!A-Za-z0-9._~+/=-]*) fatal "the join token has unexpected characters. Fix: mint a fresh one with: levelrail-cli nodes add" ;;
	esac
}

normalise_server() {
	SERVER="${SERVER#https://}"
	SERVER="${SERVER%/}"
	case "$SERVER" in
	*[!A-Za-z0-9.:_[\]-]*) fatal "--server must be host:port (got an unexpected character)" ;;
	esac
	case "$SERVER" in
	*:*) ;;
	*) SERVER="${SERVER}:9443" ;;
	esac
}

# Only resolve, connect and timeout errors abort: a TLS failure means the port answered.
check_reachable() {
	if [ "$DRY" -eq 1 ]; then
		log "[dry-run] check that ${SERVER} accepts a TCP connection"
		return 0
	fi
	rc=0
	curl -gsk --noproxy '*' -o /dev/null --connect-timeout 10 --max-time 10 "https://${SERVER}" </dev/null >/dev/null 2>&1 || rc=$?
	case "$rc" in
	6 | 7 | 28) ;;
	*) return 0 ;;
	esac
	msg="cannot reach ${SERVER}. Fix: allow inbound TCP ${SERVER##*:} on the control plane in its host firewall (ufw or firewalld) and its cloud firewall or security list, and check the host name."
	[ "$KEEP_IDENTITY" -eq 0 ] || { warn "$msg"; return 0; }
	fatal "$msg"
}

# Renames rather than deletes, so a failed enrollment can be rolled back.
set_identity_aside() {
	id_file="${STATE_DIR}/identity.json"
	stamp="$(date +%Y%m%d%H%M%S)"
	aside="${id_file}.old-${stamp}"
	if [ "$DRY" -eq 1 ]; then
		log "[dry-run] stop ${UNIT_NAME} and rename ${id_file} to ${aside}"
		IDENTITY_ASIDE="$aside"
		return 0
	fi
	systemctl stop "$UNIT_NAME" 2>/dev/null || true
	! systemctl is-active --quiet "$UNIT_NAME" || fatal "could not stop ${UNIT_NAME}, identity left in place."
	# Set before the move so a signal right after it still restores.
	IDENTITY_ASIDE="$aside"
	mv "$id_file" "$aside" || fatal "could not move ${id_file} aside."
	# A staged renewal backup would otherwise be rolled back over the new identity.
	[ ! -f "${id_file}.prev" ] || mv "${id_file}.prev" "${IDENTITY_ASIDE}.prev"
	log "Old identity kept at ${IDENTITY_ASIDE}."
}

backup_env() {
	[ -f "$ENV_FILE" ] || return 0
	backup="${ENV_FILE}.old-$(date +%Y%m%d%H%M%S)"
	if [ "$DRY" -eq 1 ]; then
		log "[dry-run] copy ${ENV_FILE} to ${backup}"
		return 0
	fi
	cp -p "$ENV_FILE" "$backup" || fatal "could not back up ${ENV_FILE}."
	ENV_BACKUP="$backup"
}

# Puts the old identity and agent.env back, unless a new identity was already issued.
restore_reenroll() {
	id_file="${STATE_DIR}/identity.json"
	systemctl stop "$UNIT_NAME" >/dev/null 2>&1
	if systemctl is-active --quiet "$UNIT_NAME"; then
		warn "could not stop ${UNIT_NAME}, nothing restored. Old identity: ${IDENTITY_ASIDE:-${id_file}}, old env: ${ENV_BACKUP:-${ENV_FILE}}."
		return
	fi
	# The move may not have happened, then identity.json is still the old one.
	[ -f "$IDENTITY_ASIDE" ] || IDENTITY_ASIDE=""
	if [ -n "$IDENTITY_ASIDE" ] && [ -f "$id_file" ]; then
		scrub_token
		systemctl restart "$UNIT_NAME"
		warn "a new identity was issued, so it was kept. To go back, rename ${IDENTITY_ASIDE} to identity.json${ENV_BACKUP:+ and ${ENV_BACKUP} to agent.env}, then restart ${UNIT_NAME}."
		return
	fi
	if [ -n "$IDENTITY_ASIDE" ]; then
		mv "$IDENTITY_ASIDE" "$id_file" || {
			warn "could not restore ${IDENTITY_ASIDE}: rename it to identity.json and restart ${UNIT_NAME}."
			return
		}
		if [ -f "${IDENTITY_ASIDE}.prev" ]; then
			mv "${IDENTITY_ASIDE}.prev" "${id_file}.prev" || warn "could not restore ${id_file}.prev"
		fi
	fi
	if [ -n "$ENV_BACKUP" ]; then
		mv "$ENV_BACKUP" "$ENV_FILE" || warn "could not restore ${ENV_FILE} from ${ENV_BACKUP}"
	else
		scrub_token
	fi
	if systemctl restart "$UNIT_NAME"; then
		warn "re-enrollment failed: the previous identity and agent.env were restored. Mint a new token before retrying, and delete the old node or pass a new --name."
	else
		warn "re-enrollment failed: the previous identity and agent.env were restored, but ${UNIT_NAME} did not restart."
	fi
}

# Runs on every exit of do_install, including fatal, set -e and signals.
on_exit() {
	set +e
	trap '' HUP INT TERM PIPE
	[ -z "$tmpbin" ] || rm -f "$tmpbin" "${tmpbin}.checksums" "${tmpbin}.checksums.sigstore.json"
	[ "$REENROLL_PENDING" -eq 0 ] || restore_reenroll
}

# An upgrade keeps the identity, which only the control plane that issued it accepts.
require_same_server() {
	[ -r "$ENV_FILE" ] || return 0
	old="$(sed -n 's/^APP_CONTROL_PLANE_ADDR=//p' "$ENV_FILE" | tail -n 1)"
	[ -z "$old" ] || [ "$old" = "$SERVER" ] ||
		fatal "this node is joined to ${old}, not ${SERVER}. Nothing was changed. Fix: to move it, re-run with --reenroll, --ca-fingerprint and a new token."
}

VERSION_FROM_MIRROR=0
# First release that publishes checksums.txt.sigstore.json, same cut as install.sh.
SIGNED_FROM="${LEVELRAIL_SIGNED_FROM:-0.2.0}"

resolve_version() {
	[ -z "$VERSION" ] || return 0
	if [ -n "${LEVELRAIL_RELEASE_BASE_URL:-}" ]; then
		VERSION="$(curl -fsSL --proto "$PROTO" --tlsv1.2 --connect-timeout 10 --max-time 30 "${LEVELRAIL_RELEASE_BASE_URL%/}/latest" 2>/dev/null | head -n 1 | tr -d ' \t\r' || true)"
		VERSION_FROM_MIRROR=1
	else
		# Other tags (kit/, desktop/) share this list and carry no agent binary.
		VERSION="$(curl -fsSL --proto "$HTTPS_ONLY" --tlsv1.2 --connect-timeout 10 --max-time 30 -H "Accept: application/vnd.github+json" \
			"https://api.github.com/repos/${REPO}/releases?per_page=30" 2>/dev/null |
			grep -o '"tag_name": *"[^"]*"' | sed 's/.*: *"\([^"]*\)"/\1/' | grep -m1 '^v[0-9][^/]*$' || true)"
	fi
	[ -n "$VERSION" ] || fatal "could not work out the newest release. Fix: pass --version vX.Y.Z."
	case "$VERSION" in
	*[!A-Za-z0-9._+-]*) fatal "the release lookup returned something that is not a version tag." ;;
	esac
}

# True for a plain x.y.z at or above SIGNED_FROM, or any tag a mirror chose.
release_needs_signature() {
	[ "$VERSION_FROM_MIRROR" -eq 0 ] || return 0
	full="${VERSION#v}"
	full="${full%%+*}"
	core="${full%%-*}"
	pre=0
	[ "$core" = "$full" ] || pre=1
	case "$core" in
	[0-9]*.[0-9]*.[0-9]*) ;;
	*) return 1 ;;
	esac
	awk -v a="$core" -v b="${SIGNED_FROM#v}" -v pre="$pre" 'BEGIN {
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
	[ "$VERIFY_MODE" != "off" ] || return 0
	if ! command -v cosign >/dev/null 2>&1; then
		[ "$VERIFY_MODE" != "require" ] || fatal "APP_INSTALL_VERIFY=require but cosign is not installed. Fix: install cosign or unset APP_INSTALL_VERIFY."
	fi
	bundle="$1.sigstore.json"
	if ! curl -fsSL --proto "$PROTO" --tlsv1.2 --connect-timeout 10 --max-time 60 -o "$bundle" "$2/checksums.txt.sigstore.json" 2>/dev/null; then
		[ "$VERIFY_MODE" != "require" ] || fatal "APP_INSTALL_VERIFY=require but ${VERSION} publishes no signature."
		if mirror_without_cosign; then
			warn_mirror_unverified
			return 0
		fi
		! release_needs_signature ||
			fatal "${VERSION} should publish checksums.txt.sigstore.json but it could not be fetched, refusing to install. Add the file to your mirror, or override with APP_INSTALL_VERIFY=off (checksum only)."
		warn "${VERSION} publishes no signature for checksums.txt, verifying the checksum only"
		return 0
	fi
	if mirror_without_cosign; then
		warn_mirror_unverified
		return 0
	fi
	if ! command -v cosign >/dev/null 2>&1; then
		log "cosign not found: verifying the SHA-256 checksum only."
		return 0
	fi
	cosign verify-blob --bundle "$bundle" --certificate-identity-regexp "$COSIGN_IDENTITY_REGEXP" \
		--certificate-oidc-issuer "$COSIGN_OIDC_ISSUER" "$1" >/dev/null 2>&1 ||
		fatal "cosign signature check of checksums.txt failed for ${VERSION}, refusing to install."
	log "Signature verified (cosign, keyless)."
}

# Mirrors the control plane installer: checksum always, cosign when present, never silently skipped.
fetch_binary() {
	dest="$1"
	if [ -n "${LEVELRAIL_BINARY_FILE:-}" ]; then
		[ -f "$LEVELRAIL_BINARY_FILE" ] || fatal "LEVELRAIL_BINARY_FILE not found: $LEVELRAIL_BINARY_FILE"
		warn "a local binary is not checksum or signature verified"
		cp "$LEVELRAIL_BINARY_FILE" "$dest"
		return
	fi
	base_url="${LEVELRAIL_RELEASE_BASE_URL:-}"
	case "$base_url" in
	'' | https://*) ;;
	http://*)
		[ "${LEVELRAIL_INSECURE_MIRROR:-}" = "1" ] || fatal "LEVELRAIL_RELEASE_BASE_URL must be https (LEVELRAIL_INSECURE_MIRROR=1 allows http for tests)"
		PROTO="=http"
		;;
	*) fatal "LEVELRAIL_RELEASE_BASE_URL must start with https://" ;;
	esac
	resolve_version
	asset="${AGENT}-linux-${GOARCH}"
	base_url="${base_url:-https://github.com/${REPO}/releases/download/${VERSION}}"
	base_url="${base_url%/}"
	# A mirror uses the documented <base>/<tag>/<asset> layout; a flat <base>/<asset> still works.
	if [ -n "${LEVELRAIL_RELEASE_BASE_URL:-}" ] &&
		curl -fsSL --proto "$PROTO" --tlsv1.2 --connect-timeout 10 --max-time 60 -o /dev/null "${base_url}/${VERSION}/checksums.txt" 2>/dev/null; then
		base_url="${base_url}/${VERSION}"
	fi
	sums="${dest}.checksums"
	curl -fsSL --proto "$PROTO" --tlsv1.2 --connect-timeout 10 --max-time 60 -o "$sums" "${base_url}/checksums.txt" 2>/dev/null ||
		fatal "no checksums.txt for ${VERSION}, refusing to install an unverified binary. Fix: pick another release with --version."
	verify_signature "$sums" "$base_url"
	expected="$(grep " ${asset}\$" "$sums" | awk '{ print $1 }')"
	[ -n "$expected" ] || fatal "${asset} is not listed in checksums.txt for ${VERSION}. Fix: pick another release with --version."
	log "Downloading ${asset} ${VERSION}..."
	curl -fsSL --proto "$PROTO" --tlsv1.2 --connect-timeout 10 --max-time 300 -o "$dest" "${base_url}/${asset}" ||
		fatal "download failed: ${base_url}/${asset}. Fix: check outbound HTTPS to github.com or pick another release."
	actual="$(sha256sum "$dest" | awk '{ print $1 }')"
	[ "$expected" = "$actual" ] || fatal "checksum mismatch for ${asset}: expected ${expected}, got ${actual}"
	log "Checksum verified."
}

write_env() {
	umask 077
	if [ "$DRY" -eq 1 ]; then
		log "[dry-run] write ${ENV_FILE} (mode 0600) with APP_CONTROL_PLANE_ADDR=${SERVER}, APP_CA_FINGERPRINT and APP_NODE_NAME when given, APP_JOIN_TOKEN=<hidden> on a first install, APP_MESH_ENABLED=1 with --mesh"
		return
	fi
	mkdir -p "$CONF_DIR"
	tmp="${ENV_FILE}.new"
	{
		printf 'APP_CONTROL_PLANE_ADDR=%s\n' "$SERVER"
		[ -z "$FINGERPRINT" ] || printf 'APP_CA_FINGERPRINT=%s\n' "$FINGERPRINT"
		[ -z "$NODE_NAME" ] || printf 'APP_NODE_NAME=%s\n' "$NODE_NAME"
		[ -z "$TOKEN" ] || printf 'APP_JOIN_TOKEN=%s\n' "$TOKEN"
		[ "$MESH" -eq 0 ] || printf 'APP_MESH_ENABLED=1\n'
	} >"$tmp"
	# An upgrade keeps what this run did not set; dropping the mesh setting would delete peer state.
	if [ "$KEEP_IDENTITY" -eq 1 ] && [ -f "$ENV_FILE" ]; then
		kept="$(awk -F= 'NR == FNR { seen[$1] = 1; next } !($1 in seen) && $1 != "APP_JOIN_TOKEN"' "$tmp" "$ENV_FILE")" ||
			fatal "could not read ${ENV_FILE}, left unchanged."
		[ -z "$kept" ] || printf '%s\n' "$kept" >>"$tmp"
	fi
	chmod 0600 "$tmp"
	mv "$tmp" "$ENV_FILE"
}

# The unit needs the mesh capabilities whenever agent.env already turns the mesh on.
keep_mesh() {
	[ -r "$ENV_FILE" ] || return 0
	v="$(sed -n 's/^APP_MESH_ENABLED=//p' "$ENV_FILE" | tail -n 1 | tr -d ' \t\r"' | tr '[:upper:]' '[:lower:]')"
	case "$v" in 1 | true | yes | on) MESH=1 ;; esac
}

# The token is single use, so drop it from disk once the identity exists.
scrub_token() {
	[ -f "$ENV_FILE" ] || return 0
	grep -q '^APP_JOIN_TOKEN=' "$ENV_FILE" || return 0
	tmp="${ENV_FILE}.new"
	umask 077
	grep -v '^APP_JOIN_TOKEN=' "$ENV_FILE" >"$tmp" || true
	chmod 0600 "$tmp"
	mv "$tmp" "$ENV_FILE"
}

wait_enrolled() {
	if [ "$DRY" -eq 1 ]; then
		log "[dry-run] wait up to ${WAIT}s for ${STATE_DIR}/identity.json and an active ${UNIT_NAME} service"
		return 0
	fi
	waited=0
	while [ "$waited" -lt "$WAIT" ]; do
		if [ -f "${STATE_DIR}/identity.json" ] && systemctl is-active --quiet "$UNIT_NAME"; then
			return 0
		fi
		sleep 2
		waited=$((waited + 2))
	done
	return 1
}

do_uninstall() {
	log "Removing the ${UNIT_NAME} service, binary and env file. Docker data and other software stay untouched."
	if [ "$DRY" -eq 0 ]; then
		[ "$(id -u)" -eq 0 ] || fatal "run as root. Fix: re-run with sudo."
	fi
	act systemctl disable --now "$UNIT_NAME" || true
	act rm -f "$UNIT_PATH" "$BIN_PATH" "$ENV_FILE"
	act close_ports "$FIREWALL_RECORD"
	act rmdir "$CONF_DIR" || true
	act systemctl daemon-reload || true
	log "The node identity in ${STATE_DIR} was kept so a reinstall rejoins as the same node. Delete the node in the control plane, then remove that directory to forget it."
}

do_install() {
	[ -n "$SERVER" ] || { usage >&2; fatal "--server is required"; }
	normalise_server
	preflight_host
	detect_arch
	has_identity=0
	[ ! -f "${STATE_DIR}/identity.json" ] || has_identity=1
	[ "$REENROLL" -eq 0 ] || [ -n "$TOKEN_FROM" ] || fatal "--reenroll needs a new join token. Fix: run 'levelrail-cli nodes add' and use --token-stdin or --token-file."
	[ "$REENROLL" -eq 0 ] || [ -n "$FINGERPRINT" ] || fatal "--reenroll needs --ca-fingerprint, the agent refuses to enroll unpinned. Fix: copy it from the join command."
	[ "$REENROLL" -eq 0 ] || warn "--reenroll fails if the control plane still has a node with this name: delete the old node first, or pass a new --name."
	if [ "$has_identity" -eq 1 ] && [ "$REENROLL" -eq 0 ]; then
		KEEP_IDENTITY=1
		require_same_server
		keep_mesh
		if [ -z "$TOKEN_FROM" ]; then
			log "This node already has an identity: upgrading in place, no token needed."
		else
			warn "this node already has an identity, so the join token will NOT be used: upgrading in place. To enroll it again, re-run with --reenroll."
			TOKEN=""
		fi
	else
		[ -n "$TOKEN_FROM" ] || fatal "a join token is required for a first install. Fix: run 'levelrail-cli nodes add' and use --token-stdin or --token-file."
		read_token
		[ -n "$TOKEN" ] || fatal "the join token is empty."
	fi
	[ "$KEEP_IDENTITY" -eq 1 ] || [ -n "$FINGERPRINT" ] ||
		warn "no --ca-fingerprint: the agent refuses to enroll unpinned unless APP_ALLOW_UNPINNED_ENROLL=1 is set for its service. Copy the fingerprint from the join command."
	check_reachable
	ensure_docker
	if [ "$DRY" -eq 1 ]; then
		log "[dry-run] download ${AGENT}-linux-${GOARCH}${VERSION:+ ${VERSION}}, verify its checksum (and cosign signature when cosign is installed), install to ${BIN_PATH}"
	else
		tmpbin="$(mktemp)"
		fetch_binary "$tmpbin"
		install -m 0755 "$tmpbin" "$BIN_PATH"
	fi
	if [ "$has_identity" -eq 1 ] && [ "$REENROLL" -eq 1 ]; then
		backup_env
		[ "$DRY" -eq 1 ] || REENROLL_PENDING=1
	fi
	write_env
	# The agent only listens when the mesh is on; 51820 is the fixed WireGuard port.
	if [ "$MESH" -eq 1 ]; then
		if [ "$DRY" -eq 1 ]; then
			log "[dry-run] open 51820/udp if ufw or firewalld is already active (LEVELRAIL_OPEN_NODE_PORTS=0 skips)"
		else
			open_ports "$FIREWALL_RECORD" 51820/udp
		fi
	fi
	if [ "$DRY" -eq 1 ]; then
		log "[dry-run] write ${UNIT_PATH}:"
		unit_text
	else
		unit_text >"$UNIT_PATH"
	fi
	act systemctl daemon-reload
	act systemctl enable "$UNIT_NAME"
	# Last step before the restart, so an earlier failure leaves the node working.
	if [ "$has_identity" -eq 1 ] && [ "$REENROLL" -eq 1 ]; then
		set_identity_aside
	fi
	act systemctl restart "$UNIT_NAME"
	if wait_enrolled; then
		REENROLL_PENDING=0
		[ -z "$ENV_BACKUP" ] || rm -f "$ENV_BACKUP"
		[ "$DRY" -eq 1 ] || scrub_token
		! logo_wanted || print_mark "Levelrail agent${VERSION:+ ${VERSION}}"
		if [ "$KEEP_IDENTITY" -eq 1 ]; then
			log "The agent is running with its existing identity."
		else
			log "The agent is running and enrolled."
		fi
		log "Next: on the control plane run 'levelrail-cli nodes list' and look for this node as online."
		log "Logs: journalctl -u ${UNIT_NAME} -f   Remove: sh install-agent.sh --uninstall"
	else
		{
			log "The agent did not enroll within ${WAIT}s."
			log "Check: journalctl -u ${UNIT_NAME} -n 50 --no-pager"
			log "Likely fixes: the control plane is unreachable from here (open TCP 9443), the join token expired or was already used (mint a new one), or APP_AGENT_ADVERTISE_HOST on the control plane does not match --server."
		} >&2
		exit 1
	fi
}

if [ "$UNINSTALL" -eq 1 ]; then
	do_uninstall
else
	trap on_exit EXIT
	trap 'exit 129' HUP
	trap 'exit 130' INT
	trap 'exit 143' TERM
	do_install
fi
