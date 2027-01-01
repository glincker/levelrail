#!/bin/sh
# Download install.sh and checksums.txt from the latest GitHub release, verify, then: sudo sh install.sh
#
# Installs the levelrail control plane binary, a systemd unit, and Docker
# (if missing) on a single Linux host.
#
# Usage: install.sh [install|check|upgrade|retain|install-cosign|uninstall|protect] [--force] [--purge] [--dry-run]
#                   [--coexist|--no-coexist] [--yes] [--no-cosign] [--http-port N]
#                   [--https-port N] [--domain HOST] [--profile minimal|standard|suite]
#                   [--template ID] [--swap|--no-swap]
#   install    (default) preflight checks, then install or repair. Safe to re-run.
#   check      (also --check) read-only server readiness report: who holds ports
#              80/443, Docker version and isolation, exposed Docker API, disk,
#              memory, firewall, and the DNS of --domain. Prints the recommended
#              install mode and the exact next command. Changes nothing, runs
#              without root (port owners are then only partly visible).
#   upgrade    replace the binary with a newer release and restart, keeping
#              the unit file and data. The previous binaries (last 3) are
#              kept in ${LEVELRAIL_INSTALL_DIR}/levelrail.releases for rollback.
#   retain     download and verify LEVELRAIL_VERSION and keep it beside the
#              installed binary, without installing it. Then run
#              `sudo levelrail rollback --to <version>` to switch to it.
#   install-cosign  install the pinned cosign release to /usr/local/bin/cosign
#              so release signatures can be verified. install and upgrade do
#              this on their own when cosign is missing.
#   protect    write the 30-protection.conf drop-in (OOM score, restart
#              backoff, memory protection) on an existing install; --dry-run
#              prints it and needs no root. install and upgrade do this too.
#   uninstall  remove the service, unit, and binary. Data is kept unless
#              --purge is given.
#   --dry-run  with install, upgrade, uninstall (and --purge) or protect: print
#              the plan and exit 0. Needs no root and changes nothing.
#   --template ID  only changes the final message: it prints the dashboard link
#              that opens the new-app form on this catalog template (same as
#              LEVELRAIL_TEMPLATE). Lowercase letters, digits and hyphens.
#   --swap     on a host with under 2 GB RAM and no swap, create a swap file
#              after the install without asking (same as LEVELRAIL_SWAP=1). It
#              runs "levelrail-cli swap --apply", so that command's refusals
#              apply: an existing swap or fstab swap line is never touched.
#   --no-swap  never offer swap (same as LEVELRAIL_SWAP=0). Without either flag
#              the installer asks once, only on an interactive terminal.
#   --force    continue even if a preflight check fails.
#   --coexist  run behind a proxy that already holds ports 80/443: ingress on
#              8088/8443, dashboard on loopback only. Chosen automatically
#              when 80/443 are taken by something else.
#   --no-coexist  do not switch automatically: a taken 80/443 fails preflight
#              (same as LEVELRAIL_COEXIST=0).
#   --yes, -y  accepted for scripts. The only prompt is the swap offer on a low
#              memory host, and --yes does not answer it. Coexist mode is
#              switched on by itself when 80/443 are taken.
#   --no-cosign  do not install cosign (same as LEVELRAIL_NO_COSIGN=1). Releases
#              are then verified by SHA-256 checksum only.
#   --http-port / --https-port  ingress ports (override the LEVELRAIL_* env).
#   --domain   your domain, only used to print the exact proxy command.
#   --email    with --domain: once the control plane is healthy, DNS points at
#              this server and ports 80/443 answer, turn on HTTPS for the
#              domain (staging certificate first). Any failed check prints the
#              reason and the exact next command; the install still succeeds.
#   --profile  server profile (same as LEVELRAIL_PROFILE): minimal keeps the
#              install as light as possible (single node, mesh, plugins and
#              experimental features off, short retention), standard is the
#              default, suite adds the mesh, plugins and every experimental
#              feature. Written to the drop-in as APP_SERVER_PROFILE, which pins
#              it: remove that line to change it from Settings. Machines under
#              LEVELRAIL_LOW_RAM_MB (default 2048) are shown a minimal
#              recommendation, never switched. See docs/profiles.md.
#
# If ufw or firewalld is already active, install and upgrade open the agent port
# (APP_AGENT_ADDR, default 9443/tcp) and 51820/udp for a second server, and
# uninstall removes the rules they added. LEVELRAIL_OPEN_NODE_PORTS=0 skips it.
#
# Chosen ports and addresses are written to a systemd drop-in,
# /etc/systemd/system/levelrail.service.d/10-install.conf, which `upgrade`
# reads back and never resets.
#
# Env overrides:
#   LEVELRAIL_VERSION        release tag to install, e.g. v0.3.0
#   LEVELRAIL_CHANNEL        stable or beta. Unset means the newest stable
#                            release, falling back to the newest pre-release
#                            while no stable release exists.
#   LEVELRAIL_INSTALL_DIR    where the binary goes (default: /usr/local/bin)
#   LEVELRAIL_DATA_DIR       control plane data dir (default: /var/lib/levelrail-data)
#   LEVELRAIL_TELEMETRY=off  no anonymous install ping (DO_NOT_TRACK=1 also works)
#   LEVELRAIL_TELEMETRY_URL  https endpoint for that ping; empty (default) sends nothing
#   LEVELRAIL_BINARY_FILE    install this local binary instead of downloading
#   LEVELRAIL_CLI_BINARY_FILE  install this local levelrail-cli, for a CLI from the
#                            same build as LEVELRAIL_BINARY_FILE or _URL
#   LEVELRAIL_BINARY_URL     download the binary from this https URL instead of a
#                            GitHub release; needs LEVELRAIL_BINARY_SHA256
#   LEVELRAIL_BINARY_SHA256  sha256 the LEVELRAIL_BINARY_URL download must match
#   LEVELRAIL_SKIP_CHECKSUM=1  install even when checksums.txt is missing or
#                            does not list the binary (unverified; opt-out only)
#   LEVELRAIL_NO_COSIGN=1    never install cosign (see --no-cosign)
#   LEVELRAIL_COSIGN_URL     download cosign from this URL instead of the pinned
#                            sigstore release (needs LEVELRAIL_COSIGN_SHA256;
#                            for tests and air-gapped mirrors)
#   LEVELRAIL_COSIGN_BIN     where cosign is installed (default: /usr/local/bin/cosign)
#   APP_INSTALL_VERIFY       signature check on checksums.txt (cosign keyless):
#                            auto (default) refuses a release from
#                            LEVELRAIL_SIGNED_FROM (default 0.2.0) up, or one named
#                            by a mirror's /latest, that has no signature bundle, and
#                            verifies it when cosign is installed; require fails
#                            unless the signature verifies; off skips it. The
#                            SHA-256 checksum is always verified. Once a
#                            signature has verified on this host, a pin under
#                            the data dir makes auto refuse unsigned releases;
#                            off still overrides it, with a warning.
#   LEVELRAIL_SOURCE_FALLBACK=1  with LEVELRAIL_RELEASE_BASE_URL set, also try github.com, the
#                            npm registry package and LEVELRAIL_FALLBACK_RELEASE_BASE_URL when
#                            the mirror is unreachable. Verification failures never fall through.
#   LEVELRAIL_RELEASE_BASE_URL  download release assets from this https mirror
#                            directory instead of GitHub (LEVELRAIL_INSECURE_MIRROR=1
#                            permits http, for tests only). With no
#                            LEVELRAIL_VERSION set, the newest tag is read from
#                            <base>/latest (plain text) instead of api.github.com.
#                            Checksum and cosign checks still run.
#   LEVELRAIL_DOCKER_MIRROR  Aliyun or AzureChinaCloud: passed as --mirror to the
#                            get.docker.com script when Docker must be installed
#   LEVELRAIL_REGISTRY_MIRROR  registry host[/path] prefix, e.g. m.daocloud.io.
#                            Seeds the registry.mirror_prefix runtime setting
#                            through APP_REGISTRY_MIRROR_PREFIX in the drop-in
#   --bundle FILE            install from an offline bundle made by
#                            levelrail bundle create. No network is used and
#                            every file is verified before an image is loaded.
#   --bundle-sha256 HEX      sha256 of the whole bundle tar, from the output of
#                            levelrail bundle create. A bundle must be signed;
#                            only this value lets an unsigned one install, and
#                            a host that verified a signed release never does.
#   --sigstore-trusted-root FILE  trusted_root.json for signature checks on a host
#                            that cannot reach Sigstore (env
#                            LEVELRAIL_SIGSTORE_TRUSTED_ROOT). Get it from the
#                            operator over a trusted channel, never from the
#                            bundle. Without it a root-owned cached root
#                            under ~/.sigstore or the data dir is used.
#   LEVELRAIL_BUNDLE_MAX_BYTES  largest bundle accepted (default 64 GiB)
#   LEVELRAIL_BUNDLE_MAX_FILES  most entries accepted (default 4096)
#   LEVELRAIL_INSTALL_CLI    0 skips installing levelrail-cli to /usr/local/bin
#                            (default: installed from the same release)
#   LEVELRAIL_PUBLIC_IP      skip public IP discovery
#   LEVELRAIL_SKIP_REACHABILITY=1  skip the external port 80/443 self-test
#   LEVELRAIL_MIN_RAM_MB     RAM warning threshold (default: 1024)
#   LEVELRAIL_MIN_DISK_GB    free disk requirement (default: 10)
#   LEVELRAIL_MIN_DOCKER_MAJOR  minimum Docker major version (default: 24)
#   LEVELRAIL_HEALTH_WAIT    seconds to wait for the service (default: 60)
#   LEVELRAIL_LOG_LINES      service log lines shown when it fails to start (default: 40)
#   LEVELRAIL_CONFIGURE_UFW  set to 1 to allow SSH, 80/tcp, 443/tcp, and 443/udp in
#                            ufw and enable it if inactive. Off by default.
#   LEVELRAIL_NO_BANNER      set to 1 to leave the logo out of the final message
#   LEVELRAIL_DASHBOARD_PORT dashboard/API port (default: 8080). If taken and
#                            left at its default, the installer picks the
#                            next free port automatically; set this to pin one.
#   LEVELRAIL_HTTP_PORT      ingress HTTP port (default: 80)
#   LEVELRAIL_HTTPS_PORT     ingress HTTPS port (default: 443). Moving either
#                            ingress port off 80/443 disables automatic ACME
#                            TLS (Let's Encrypt only validates those two), so
#                            the installer never does this on its own; it
#                            fails preflight instead and tells you to set
#                            these explicitly once you've accepted that trade.
#   LEVELRAIL_COEXIST        1 is the same as --coexist
#   LEVELRAIL_COEXIST_HTTP_PORT / LEVELRAIL_COEXIST_HTTPS_PORT  ingress ports
#                            coexist mode uses (default: 8088 / 8443)
#   LEVELRAIL_RUNTIME        auto (default), docker, podman or existing, same as
#                            --runtime. Podman is never installed for you.
#   LEVELRAIL_PODMAN_SOCKET  Podman API socket written as APP_CONTAINER_RUNTIME_SOCKET
#                            (default: unix:///run/podman/podman.sock)
#   APP_PUBLIC_HOST          written to the drop-in when set
#   LEVELRAIL_SOCKET_ACTIVATION  systemd owns the ingress sockets, so a
#                            restart or upgrade of the control plane queues
#                            connections instead of refusing them (see
#                            docs/resilience.md). On by default for a new
#                            install; set 0 to opt out (the control plane
#                            then binds 80/443 itself). On upgrade, unset
#                            keeps the current mode, 1 switches an existing
#                            install over (one brief stop) and 0 switches
#                            it back.

set -eu

REPO="glincker/levelrail"
BINARY_NAME="levelrail"
SERVICE_NAME="levelrail"
INSTALL_DIR="${LEVELRAIL_INSTALL_DIR:-/usr/local/bin}"
DATA_DIR="${LEVELRAIL_DATA_DIR:-/var/lib/levelrail-data}"
UNIT_PATH="/etc/systemd/system/${SERVICE_NAME}.service"
SOCKET_ACTIVATION="${LEVELRAIL_SOCKET_ACTIVATION:-}"
HTTP_SOCKET_UNIT="${SERVICE_NAME}-http.socket"
HTTPS_SOCKET_UNIT="${SERVICE_NAME}-https.socket"
BIN_PATH="${INSTALL_DIR}/${BINARY_NAME}"
RELEASES_DIR="${LEVELRAIL_RELEASES_DIR:-${INSTALL_DIR}/${BINARY_NAME}.releases}"
DASHBOARD_PORT="${LEVELRAIL_DASHBOARD_PORT:-8080}"
DASHBOARD_PORT_PINNED=0
[ -z "${LEVELRAIL_DASHBOARD_PORT:-}" ] || DASHBOARD_PORT_PINNED=1
DASHBOARD_BIND=""
HTTP_PORT="${LEVELRAIL_HTTP_PORT:-80}"
HTTPS_PORT="${LEVELRAIL_HTTPS_PORT:-443}"
HTTP_PORT_PINNED=0
HTTPS_PORT_PINNED=0
[ -z "${LEVELRAIL_HTTP_PORT:-}" ] || HTTP_PORT_PINNED=1
[ -z "${LEVELRAIL_HTTPS_PORT:-}" ] || HTTPS_PORT_PINNED=1
COEXIST=0
NO_COEXIST=0
[ "${LEVELRAIL_COEXIST:-}" != "1" ] || COEXIST=1
[ "${LEVELRAIL_COEXIST:-}" != "0" ] || NO_COEXIST=1
COEXIST_ACTIVE=0
SETTINGS_CHANGED=0
COEXIST_HTTP_PORT="${LEVELRAIL_COEXIST_HTTP_PORT:-8088}"
COEXIST_HTTPS_PORT="${LEVELRAIL_COEXIST_HTTPS_PORT:-8443}"
DOMAIN_HINT="${LEVELRAIL_DOMAIN:-}"
EMAIL_HINT="${LEVELRAIL_EMAIL:-}"
REACH_STATE="skipped"
BLOCKED_PORTS=""
# Set here so offline runs, which skip discovery, stay clean under set -u.
PUBLIC_IP=""
PUBLIC_HOST="${APP_PUBLIC_HOST:-}"
PUBLIC_HOST_PINNED=0
[ -z "$PUBLIC_HOST" ] || PUBLIC_HOST_PINNED=1
SERVER_PROFILE="${LEVELRAIL_PROFILE:-}"
PROFILE_PINNED=0
[ -z "$SERVER_PROFILE" ] || PROFILE_PINNED=1
REGISTRY_MIRROR="${LEVELRAIL_REGISTRY_MIRROR:-}"
REGISTRY_MIRROR_PINNED=0
[ -z "$REGISTRY_MIRROR" ] || REGISTRY_MIRROR_PINNED=1
DOCKER_MIRROR="${LEVELRAIL_DOCKER_MIRROR:-}"
LOW_RAM_MB="${LEVELRAIL_LOW_RAM_MB:-2048}"
SWAP_CHOICE="${LEVELRAIL_SWAP:-ask}"
SWAP_SIZE_MB="${LEVELRAIL_SWAP_MB:-}"
SWAP_APPROVED=0
RUNTIME_CHOICE="${LEVELRAIL_RUNTIME:-auto}"
RUNTIME_PINNED=0
[ "$RUNTIME_CHOICE" = "auto" ] || RUNTIME_PINNED=1
RUNTIME=""
PODMAN_SOCKET="${LEVELRAIL_PODMAN_SOCKET:-unix:///run/podman/podman.sock}"
DROPIN_DIR="/etc/systemd/system/${SERVICE_NAME}.service.d"
DROPIN_PATH="${DROPIN_DIR}/10-install.conf"
PROXY_DOCS_URL="https://docs.levelrail.com/behind-an-existing-proxy"
TUNNEL_DOCS_URL="https://docs.levelrail.com/cloudflare-tunnel"
# The dashboard is plain HTTP until the operator configures a domain with TLS.
DASHBOARD_SCHEME="http"
HTTPS_ONLY="=https"
MIN_RAM_MB="${LEVELRAIL_MIN_RAM_MB:-1024}"
MIN_DISK_GB="${LEVELRAIL_MIN_DISK_GB:-10}"
MIN_DOCKER_MAJOR="${LEVELRAIL_MIN_DOCKER_MAJOR:-24}"
HEALTH_WAIT="${LEVELRAIL_HEALTH_WAIT:-60}"
LOG_LINES="${LEVELRAIL_LOG_LINES:-40}"
VERIFY_MODE="${APP_INSTALL_VERIFY:-auto}"
SIGNATURE_PIN="${DATA_DIR}/release-signature.pin"
FIREWALL_RECORD="${DATA_DIR}/installer-firewall-rules"
# First release that publishes checksums.txt.sigstore.json, same cut as install-cli.sh.
SIGNED_FROM="${LEVELRAIL_SIGNED_FROM:-0.2.0}"
VERSION_FROM_MIRROR=0
PIN_ESCAPE="Install cosign and retry, override once with APP_INSTALL_VERIFY=off, or clear the pin with: sudo ${BINARY_NAME} self-upgrade --unpin-signature"

# Defined early: the offline bundle check runs before the rest of the script.
signature_pinned() { [ -e "$SIGNATURE_PIN" ]; }

# Fails closed once pinned: a stripped signature must not downgrade silently.
signature_unavailable() {
	! signature_pinned || fatal "$1, and this host only accepts signed releases since it verified one (${SIGNATURE_PIN}). ${PIN_ESCAPE}"
}

COSIGN_IDENTITY_REGEXP="^https://github\\.com/${REPO}/\\.github/workflows/release\\.yml@refs/(tags/v.*|heads/main)\$"
COSIGN_OIDC_ISSUER="https://token.actions.githubusercontent.com"
COSIGN_VERSION="v3.1.3"
# SHA-256 of sigstore/cosign ${COSIGN_VERSION} cosign-linux-<arch>, from the release's cosign_checksums.txt.
COSIGN_SHA256_AMD64="4629c757b7618056f8ddd7e2625ae9fdd94c0372a65049520bc7d9df9efc7f71"
COSIGN_SHA256_ARM64="c5d324e091826b0d7a78eb16fef316450b4eb9aaec045611c08ba06f5e73220a"
COSIGN_BIN="${LEVELRAIL_COSIGN_BIN:-/usr/local/bin/cosign}"
COSIGN_MARK="${COSIGN_BIN}.installed-by-levelrail"
NO_COSIGN=0
[ "${LEVELRAIL_NO_COSIGN:-0}" != "1" ] || NO_COSIGN=1

log() { printf '%s\n' "$*"; }
warn() { printf 'warning: %s\n' "$*" >&2; }
fatal() {
	printf 'error: %s\n' "$*" >&2
	exit 1
}

# installping:begin
# Anonymous install ping (docs/install-ping.md). Sends nothing while the URL is
# empty, runs in the background and never fails the run.
TELEMETRY_DOCS_URL="https://docs.levelrail.com/install-ping"

telemetry_env_off() {
	[ "${DO_NOT_TRACK:-}" != "1" ] || return 0
	case "${LEVELRAIL_TELEMETRY:-}" in off | OFF | 0 | false) return 0 ;; esac
	return 1
}

telemetry_url() {
	ping_url="${LEVELRAIL_TELEMETRY_URL:-}"
	[ -n "$ping_url" ] || ping_url="$(setting LEVELRAIL_TELEMETRY_URL)"
	case "$ping_url" in https://*) printf '%s' "$ping_url" ;; esac
}

# telemetry_remember keeps an env opt-out, which the service does not inherit.
telemetry_remember() {
	telemetry_env_off || return 0
	{ mkdir -p "$DATA_DIR" && : >"$DATA_DIR/install-ping-off"; } 2>/dev/null || true
}

# telemetry_send EVENT VERSION
telemetry_send() {
	! telemetry_env_off || return 0
	[ ! -e "$DATA_DIR/install-ping-off" ] || return 0
	case "${CI:-}" in '' | 0 | false) ;; *) return 0 ;; esac
	case "${APP_DEMO_MODE:-}" in '' | 0 | false) ;; *) return 0 ;; esac
	[ "$OFFLINE" -eq 0 ] || return 0
	case "$1" in install | upgrade) [ -z "${LEVELRAIL_BINARY_FILE:-}${LEVELRAIL_BINARY_URL:-}" ] || return 0 ;; esac
	case "$2" in *-dev* | *-dirty | *-g[0-9a-f]* | *[!A-Za-z0-9.-]*) return 0 ;; v[0-9]*.[0-9]*.[0-9]* | [0-9]*.[0-9]*.[0-9]*) ;; *) return 0 ;; esac
	ping_to="$(telemetry_url)"
	[ -n "$ping_to" ] || return 0
	ping_id="$(cat "$DATA_DIR/install-ping-id" 2>/dev/null || true)"
	case "$ping_id" in *[!0-9a-f]*) ping_id="" ;; esac
	if [ "${#ping_id}" -ne 32 ]; then
		[ "$1" != "uninstall" ] || return 0
		ping_id="$(od -An -N16 -tx1 /dev/urandom 2>/dev/null | tr -d ' \n')"
		[ "${#ping_id}" -eq 32 ] || return 0
		{ mkdir -p "$DATA_DIR" && (umask 077 && printf '%s\n' "$ping_id" >"$DATA_DIR/install-ping-id"); } 2>/dev/null || return 0
	fi
	[ "$1" != "install" ] || { printf 'script\n' >"$DATA_DIR/install-ping-method"; } 2>/dev/null || true
	ping_body="$(printf '{"instance_id":"%s","event":"%s","version":"%s","os":"linux","arch":"%s","install_method":"script"}' "$ping_id" "$1" "$2" "${GOARCH:-unknown}")"
	curl -fsS --proto '=https' --tlsv1.2 --connect-timeout 2 --max-time 3 -H 'Content-Type: application/json' --data "$ping_body" "$ping_to" </dev/null >/dev/null 2>&1 &
	return 0
}

telemetry_notice() {
	if telemetry_env_off || [ -e "$DATA_DIR/install-ping-off" ]; then
		log "Anonymous install ping: off."
	elif [ -z "$(telemetry_url)" ]; then
		log "Anonymous install ping: no endpoint set, nothing is sent (${TELEMETRY_DOCS_URL})."
	else
		log "Anonymous install ping: on, turn off with: sudo APP_DATA_DIR=${DATA_DIR} ${BINARY_NAME} telemetry off (${TELEMETRY_DOCS_URL})."
	fi
}
# installping:end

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

# headline shows the mark beside the success line, or the plain line when the mark is off.
headline() {
	if logo_wanted; then print_mark "$1"; else log "$1"; fi
}

usage() {
	cat <<'EOF'
Usage: install.sh [install|check|upgrade|retain|install-cosign|uninstall|protect] [--force] [--purge] [--dry-run]
                  [--coexist|--no-coexist] [--yes] [--no-cosign] [--http-port N]
                  [--https-port N] [--domain HOST] [--email ADDRESS]
                  [--profile minimal|standard|suite] [--runtime auto|docker|podman|existing]
                  [--template ID] [--swap|--no-swap]
  install    (default) preflight checks, then install or repair
  check      (also --check) read-only readiness report and recommended mode
  protect    write the out-of-memory protection drop-in on an existing install
             (--dry-run prints it without root and changes nothing)
  upgrade    replace the binary with a newer release and restart
  retain     download and verify LEVELRAIL_VERSION and keep it for rollback
  install-cosign  install cosign so release signatures can be verified
  uninstall  remove the service, unit, and binary (data kept unless --purge)
  --dry-run  with install, upgrade, uninstall (--purge) or protect: print the
             plan, exit 0, need no root and change nothing
  --template  print the dashboard link that opens the new-app form on this
             catalog template (also LEVELRAIL_TEMPLATE): letters a-z, digits, hyphen
  --force    continue even if a preflight check fails
  --coexist  ingress on 8088/8443 and dashboard on loopback, for a server
             whose ports 80/443 an existing proxy already holds (chosen
             automatically when they are taken)
  --no-coexist  fail preflight instead of switching to coexist mode
  --swap     create a swap file after install on a host under 2 GB RAM with no
             swap, without asking (also LEVELRAIL_SWAP=1; size LEVELRAIL_SWAP_MB)
  --no-swap  never offer swap (also LEVELRAIL_SWAP=0)
  --yes      accepted for scripts. The only prompt is the swap offer, and --yes does not answer it
  --no-cosign  do not install cosign (checksum-only verification)
  --bundle   FILE: install from an offline bundle (levelrail bundle create), no network
  --email    with --domain: enable HTTPS (staging first) once healthy, DNS and
             ports 80/443 pass; otherwise print what failed and the next command
  --profile  minimal, standard (default) or suite: which optional subsystems start
  --runtime  auto (default): use a working Docker, else an existing Podman, else
             install Docker. docker: Docker, installed if missing. podman: an
             existing Podman (never installed here), best-effort. existing:
             Docker or Podman already on the host, install nothing.
Environment (full list in the header of this file):
  LEVELRAIL_VERSION=vX.Y.Z   install this release instead of the newest
  LEVELRAIL_CHANNEL=beta     follow pre-releases
  LEVELRAIL_BINARY_FILE=P    install a local binary (not signature or checksum verified)
  LEVELRAIL_CLI_BINARY_FILE=P    install a local levelrail-cli from the same build
  LEVELRAIL_DASHBOARD_PORT / LEVELRAIL_HTTP_PORT / LEVELRAIL_HTTPS_PORT
  LEVELRAIL_OPEN_NODE_PORTS=0     do not open the second-server ports in ufw or firewalld
  LEVELRAIL_SKIP_REACHABILITY=1   skip the inbound port 80/443 probe
  LEVELRAIL_TELEMETRY=off         no anonymous install ping (DO_NOT_TRACK=1 too)
EOF
}

MODE="install"
DRY_RUN=0
TEMPLATE_ID="${LEVELRAIL_TEMPLATE:-}"
FORCE=0
PURGE=0
BUNDLE_FILE=""
BUNDLE_DIR=""
BUNDLE_VERSION=""
BUNDLE_SIG_OK=0
BUNDLE_SHA256="${LEVELRAIL_BUNDLE_SHA256:-}"
BUNDLE_IDX=""
SIGSTORE_ROOT="${LEVELRAIL_SIGSTORE_TRUSTED_ROOT:-}"
OFFLINE=0
while [ "$#" -gt 0 ]; do
	arg="$1"
	shift
	case "$arg" in
	--http-port | --https-port | --domain | --email | --profile | --runtime | --template | --bundle | --bundle-sha256 | --sigstore-trusted-root)
		[ "$#" -gt 0 ] || fatal "$arg needs a value"
		arg="$arg=$1"
		shift
		;;
	esac
	case "$arg" in
	install | check | upgrade | retain | install-cosign | uninstall | protect) MODE="$arg" ;;
	--dry-run) DRY_RUN=1 ;;
	--check) MODE="check" ;;
	--no-coexist) NO_COEXIST=1 ;;
	--no-cosign) NO_COSIGN=1 ;;
	--swap) SWAP_CHOICE=1 ;;
	--no-swap) SWAP_CHOICE=0 ;;
	--force) FORCE=1 ;;
	--purge) PURGE=1 ;;
	--coexist)
		COEXIST=1
		NO_COEXIST=0
		;;
	--yes | -y) ;;
	--http-port=*)
		HTTP_PORT="${arg#*=}"
		HTTP_PORT_PINNED=1
		;;
	--https-port=*)
		HTTPS_PORT="${arg#*=}"
		HTTPS_PORT_PINNED=1
		;;
	--domain=*) DOMAIN_HINT="${arg#*=}" ;;
	--template=*) TEMPLATE_ID="${arg#*=}" ;;
	--bundle=*)
		BUNDLE_FILE="${arg#*=}"
		OFFLINE=1
		;;
	--bundle-sha256=*) BUNDLE_SHA256="${arg#*=}" ;;
	--sigstore-trusted-root=*) SIGSTORE_ROOT="${arg#*=}" ;;
	--email=*) EMAIL_HINT="${arg#*=}" ;;
	--runtime=*)
		RUNTIME_CHOICE="${arg#*=}"
		RUNTIME_PINNED=1
		;;
	--profile=*)
		SERVER_PROFILE="${arg#*=}"
		PROFILE_PINNED=1
		;;
	-h | --help)
		usage
		exit 0
		;;
	*) fatal "unknown argument: $arg (see --help)" ;;
	esac
done
[ "$PURGE" -eq 0 ] || [ "$MODE" = "uninstall" ] || fatal "--purge only applies to uninstall"
case "$RUNTIME_CHOICE" in
auto | docker | podman | existing) ;;
*) fatal "--runtime must be auto, docker, podman or existing, got: $RUNTIME_CHOICE" ;;
esac
case "$SWAP_CHOICE" in
ask | 0 | 1) ;;
*) fatal "LEVELRAIL_SWAP must be 0 or 1, got: $SWAP_CHOICE" ;;
esac
case "$SWAP_SIZE_MB" in
*[!0-9]*) fatal "LEVELRAIL_SWAP_MB must be a number of MiB, got: $SWAP_SIZE_MB" ;;
esac
case "$VERIFY_MODE" in
auto | require | off) ;;
*) fatal "APP_INSTALL_VERIFY must be auto, require or off, got: $VERIFY_MODE" ;;
esac

# These values land in a systemd unit and, for DATA_DIR, in rm -rf on purge.
safe_dir() {
	case "$2" in
	/ | /bin | /boot | /dev | /etc | /home | /lib | /lib64 | /opt | /proc | /root | /run | /sbin | /srv | /sys | /tmp | /usr | /usr/bin | /usr/local | /usr/local/bin | /var | /var/lib)
		if [ "$1" = "LEVELRAIL_DATA_DIR" ]; then fatal "$1 must not be a system directory: $2"; fi
		;;
	esac
	case "$2" in
	/*) ;;
	*) fatal "$1 must be an absolute path: $2" ;;
	esac
	case "$2" in
	*[!A-Za-z0-9._/-]* | *..*) fatal "$1 may only contain letters, digits, dot, dash, underscore and slash, and no '..': $2" ;;
	esac
}
safe_port() {
	case "$2" in
	'' | *[!0-9]*) fatal "$1 must be a port number: $2" ;;
	esac
	{ [ "$2" -ge 1 ] && [ "$2" -le 65535 ]; } || fatal "$1 must be between 1 and 65535: $2"
}
safe_host() {
	case "$2" in
	'') return 0 ;;
	*[!A-Za-z0-9.:-]*) fatal "$1 may only contain letters, digits, dot, colon and dash: $2" ;;
	esac
}
safe_dir LEVELRAIL_DATA_DIR "$DATA_DIR"
safe_dir LEVELRAIL_INSTALL_DIR "$INSTALL_DIR"
safe_port LEVELRAIL_DASHBOARD_PORT "$DASHBOARD_PORT"
safe_port LEVELRAIL_HTTP_PORT "$HTTP_PORT"
safe_port LEVELRAIL_HTTPS_PORT "$HTTPS_PORT"
safe_port LEVELRAIL_COEXIST_HTTP_PORT "$COEXIST_HTTP_PORT"
safe_port LEVELRAIL_COEXIST_HTTPS_PORT "$COEXIST_HTTPS_PORT"
safe_host APP_PUBLIC_HOST "$PUBLIC_HOST"
safe_host --domain "$DOMAIN_HINT"
case "$EMAIL_HINT" in *[!A-Za-z0-9._%+@-]*) fatal "--email has characters an address cannot contain" ;; esac
# Allow list: the value reaches a piped shell script, so no free text.
case "$DOCKER_MIRROR" in
'' | Aliyun | AzureChinaCloud) ;;
*) fatal "LEVELRAIL_DOCKER_MIRROR must be Aliyun or AzureChinaCloud, got: $DOCKER_MIRROR" ;;
esac
# host[/path] only: it is written into a systemd unit and used as an image prefix.
case "$REGISTRY_MIRROR" in
'') ;;
*[!A-Za-z0-9._/:-]* | */ | /* | *//* | *:*:* | *..*) fatal "LEVELRAIL_REGISTRY_MIRROR must be a registry host with an optional path, no scheme or spaces: $REGISTRY_MIRROR" ;;
esac
case "$SERVER_PROFILE" in
'' | minimal | standard | suite) ;;
*) fatal "--profile must be minimal, standard or suite, got: $SERVER_PROFILE" ;;
esac
# The id is only printed inside a URL, never run, but keep it to a strict pattern.
case "$TEMPLATE_ID" in
*[!a-z0-9-]*) fatal "--template (LEVELRAIL_TEMPLATE) may only contain lowercase letters, digits and hyphens: $TEMPLATE_ID" ;;
esac
[ "${#TEMPLATE_ID}" -le 64 ] || fatal "--template (LEVELRAIL_TEMPLATE) must be at most 64 characters"
case "$MODE" in
retain | install-cosign) [ "$DRY_RUN" -eq 0 ] || fatal "--dry-run is not supported for ${MODE}" ;;
esac
case "${LEVELRAIL_VERSION:-}" in
*[!A-Za-z0-9._+-]*) fatal "LEVELRAIL_VERSION may only contain letters, digits, dot, dash, plus and underscore" ;;
esac

# bundle_arch maps uname to the bundle's architecture names.
bundle_arch() {
	case "$(uname -m)" in
	x86_64 | amd64) printf amd64 ;;
	aarch64 | arm64) printf arm64 ;;
	esac
}

# bundle_open verifies the whole bundle before anything is loaded or installed:
# entry types and paths, manifest sha256 of every file, no extra files,
# checksums.txt for the binaries and install.sh, then the signature.
bundle_open() {
	[ -f "$BUNDLE_FILE" ] || fatal "bundle not found: $BUNDLE_FILE"
	command -v tar >/dev/null 2>&1 || fatal "tar is required to open the bundle"
	tar --version 2>/dev/null | grep -q 'GNU tar' || fatal "GNU tar is required to open the bundle safely (this host's tar is not GNU tar). Install it, or use: levelrail bundle apply"
	command -v sha256sum >/dev/null 2>&1 || fatal "sha256sum is required to verify the bundle"
	b_max="${LEVELRAIL_BUNDLE_MAX_BYTES:-68719476736}"
	b_max_files="${LEVELRAIL_BUNDLE_MAX_FILES:-4096}"
	b_size="$(wc -c <"$BUNDLE_FILE" | tr -d ' ')"
	[ "$b_size" -le "$b_max" ] || fatal "bundle is ${b_size} bytes, over LEVELRAIL_BUNDLE_MAX_BYTES (${b_max})"
	b_tar_sha="$(sha256sum "$BUNDLE_FILE" | awk '{ print $1 }')"
	log "Bundle sha256: ${b_tar_sha} (compare it with the value printed by levelrail bundle create)"
	if [ -n "$BUNDLE_SHA256" ]; then
		b_want_sha="$(printf '%s' "$BUNDLE_SHA256" | tr 'A-F' 'a-f')"
		[ "$b_want_sha" = "$b_tar_sha" ] || fatal "bundle sha256 ${b_tar_sha} does not match --bundle-sha256 (${b_want_sha}), refusing it"
	fi
	# One listing feeds every check below. --numeric-owner keeps the columns fixed.
	b_list="$(tar --numeric-owner -tvf "$BUNDLE_FILE" 2>/dev/null)" || fatal "cannot read ${BUNDLE_FILE} as a tar archive"
	b_count="$(printf '%s\n' "$b_list" | wc -l | tr -d ' ')"
	[ "$b_count" -le "$b_max_files" ] || fatal "bundle holds ${b_count} entries, over LEVELRAIL_BUNDLE_MAX_FILES (${b_max_files})"
	printf '%s\n' "$b_list" | awk 'substr($0, 1, 1) != "-" { bad = 1 } END { exit bad }' ||
		fatal "bundle holds an entry that is not a plain file (directory, link or device), refusing it"
	printf '%s\n' "$b_list" | awk '{ for (i = 0; i < 5; i++) sub(/^[^ ]+ +/, ""); if ($0 ~ /^\// || $0 ~ /(^|\/)\.\.(\/|$)/) bad = 1 } END { exit bad }' ||
		fatal "bundle holds an unsafe path (absolute or ..), refusing it"
	b_total="$(printf '%s\n' "$b_list" | awk '{ s += $3 } END { print s + 0 }')"
	[ "$b_total" -le "$b_max" ] || fatal "bundle content is ${b_total} bytes, over LEVELRAIL_BUNDLE_MAX_BYTES (${b_max})"
	BUNDLE_DIR="$(mktemp -d)"
	trap 'rm -rf "${BUNDLE_DIR:-}"' EXIT
	tar -xf "$BUNDLE_FILE" -C "$BUNDLE_DIR" || fatal "could not extract ${BUNDLE_FILE}"
	[ -f "$BUNDLE_DIR/manifest.json" ] || fatal "bundle has no manifest.json"
	b_sums="$(awk -F'"' '/^ *"(path|file)":/ { p = $4 } /^ *"sha256":/ && p != "" { print $4 "  " p; p = "" }' "$BUNDLE_DIR/manifest.json")"
	[ -n "$b_sums" ] || fatal "bundle manifest lists no files"
	b_bad="$(printf '%s\n' "$b_sums" | (cd "$BUNDLE_DIR" && sha256sum -c 2>&1) | grep -v ': OK$' || true)"
	[ -z "$b_bad" ] || fatal "bundle verification failed (sha256 mismatch or missing file), nothing was loaded or installed:
${b_bad}"
	(cd "$BUNDLE_DIR" && find . -type f | sed 's|^\./||' | sort) >"$BUNDLE_DIR/.found"
	{
		printf '%s\n' "$b_sums" | awk '{ print $2 }'
		echo manifest.json
	} | sort >"$BUNDLE_DIR/.listed"
	b_extra="$(comm -13 "$BUNDLE_DIR/.listed" "$BUNDLE_DIR/.found" | grep -v '^\.\(found\|listed\)$' || true)"
	rm -f "$BUNDLE_DIR/.found" "$BUNDLE_DIR/.listed"
	[ -z "$b_extra" ] || fatal "bundle holds files its manifest does not list: ${b_extra}"
	BUNDLE_VERSION="$(awk -F'"' '/^  "version":/ { print $4 }' "$BUNDLE_DIR/manifest.json")"
	case "$BUNDLE_VERSION" in
	"" | *[!A-Za-z0-9._+-]*) fatal "bundle manifest has no valid version" ;;
	esac
	b_arch="$(bundle_arch)"
	[ -n "$b_arch" ] && [ -f "$BUNDLE_DIR/bin/levelrail-linux-${b_arch}" ] ||
		fatal "this bundle has no binary for $(uname -m). Create it with --arch for this host."
	[ -f "$BUNDLE_DIR/checksums.txt" ] || fatal "bundle has no checksums.txt"
	for b_file in "$BUNDLE_DIR"/bin/* "$BUNDLE_DIR/install.sh"; do
		b_name="$(basename "$b_file")"
		b_want="$(awk -v n="$b_name" '$2 == n || $2 == "*" n { print $1 }' "$BUNDLE_DIR/checksums.txt")"
		[ -n "$b_want" ] || fatal "${b_name} is not listed in the bundle's checksums.txt"
		[ "$(sha256sum "$b_file" | awk '{ print $1 }')" = "$b_want" ] || fatal "${b_name} does not match the bundle's checksums.txt"
	done
	bundle_signature
	log "Bundle ${BUNDLE_VERSION} verified."
}

# trusted_root_ok is true for a root file only root can have written.
trusted_root_ok() {
	[ -f "$1" ] && [ "$(stat -c %u "$1" 2>/dev/null)" = "0" ] && [ -z "$(find "$1" -maxdepth 0 -perm /022 2>/dev/null)" ]
}

# sigstore_root_resolve prints the trusted root file for offline cosign: the
# operator's own file, else a root-owned cached one. It never reads the bundle.
sigstore_root_resolve() {
	[ -z "$SIGSTORE_ROOT" ] || {
		[ -f "$SIGSTORE_ROOT" ] || fatal "--sigstore-trusted-root ${SIGSTORE_ROOT} is not a file"
		printf '%s' "$SIGSTORE_ROOT"
		return 0
	}
	for r_c in "${HOME:-/root}/.sigstore/root/tuf-repo-cdn.sigstore.dev/targets/trusted_root.json" \
		"${LEVELRAIL_DATA_DIR:-/var/lib/levelrail-data}/sigstore-tuf/tuf-repo-cdn.sigstore.dev/targets/trusted_root.json"; do
		if trusted_root_ok "$r_c"; then
			printf '%s' "$r_c"
			return 0
		fi
	done
	return 0
}

# cosign_verify_blob runs cosign with the resolved trusted root so no TUF
# refresh is attempted.
cosign_verify_blob() {
	cv_root="$(sigstore_root_resolve)"
	if [ -n "$cv_root" ]; then
		cosign verify-blob --trusted-root "$cv_root" "$@"
	else
		cosign verify-blob "$@"
	fi
}

OFFLINE_ROOT_HINT="On a host that cannot reach Sigstore, supply a trusted root with LEVELRAIL_SIGSTORE_TRUSTED_ROOT=FILE or --sigstore-trusted-root FILE (trusted_root.json from a connected machine, carried over a trusted channel)."

# bundle_signature fails closed: a bundle must carry a signature that cosign
# verifies offline. Without one (no bundle, no cosign) it installs only when the
# operator pinned the tar's sha256 and the host never verified a signed release.
bundle_signature() {
	b_sig="$BUNDLE_DIR/checksums.txt.sigstore.json"
	b_help="Verify it on a connected machine: cosign verify-blob --bundle checksums.txt.sigstore.json --certificate-identity-regexp '${COSIGN_IDENTITY_REGEXP}' --certificate-oidc-issuer ${COSIGN_OIDC_ISSUER} checksums.txt"
	if [ "$VERIFY_MODE" = "off" ]; then
		warn "SIGNATURE NOT VERIFIED: APP_INSTALL_VERIFY=off. ${b_help}"
		return 0
	fi
	b_why=""
	if [ ! -f "$b_sig" ]; then
		b_why="the bundle carries no signature bundle"
	elif ! command -v cosign >/dev/null 2>&1; then
		b_why="cosign is not installed on this host"
	fi
	# The CLI verified this exact tar and pins its sha256 (checked in bundle_open).
	if [ "${LEVELRAIL_BUNDLE_PREVERIFIED:-}" = "1" ] && [ -n "$BUNDLE_SHA256" ]; then
		BUNDLE_SIG_OK=1
		log "Signature already verified by the levelrail CLI for this exact bundle (sha256 matched)."
		bundle_images_index
		return 0
	fi
	if [ -z "$b_why" ]; then
		cosign_verify_blob --bundle "$b_sig" --certificate-identity-regexp "$COSIGN_IDENTITY_REGEXP" \
			--certificate-oidc-issuer "$COSIGN_OIDC_ISSUER" "$BUNDLE_DIR/checksums.txt" >/dev/null 2>&1 ||
			fatal "cosign could not verify the bundle signature refusing to install. ${OFFLINE_ROOT_HINT} ${b_help}"
		BUNDLE_SIG_OK=1
		log "Signature verified (cosign, keyless)."
		bundle_images_index
		return 0
	fi
	[ "$VERIFY_MODE" != "require" ] || fatal "APP_INSTALL_VERIFY=require but ${b_why}"
	signature_unavailable "$b_why"
	if [ -n "$BUNDLE_SHA256" ]; then
		warn "SIGNATURE NOT VERIFIED: ${b_why}. Installing because the bundle sha256 matches the --bundle-sha256 you supplied."
		return 0
	fi
	fatal "${b_why}, so this bundle cannot be authenticated, refusing to install. Pass the sha256 printed by levelrail bundle create as --bundle-sha256 HEX, or ${b_help}"
}

# bundle_index_required is true when this bundle's release signs images.json
# (1.7.5 and later). An unreadable version counts as new.
bundle_index_required() {
	b_v="${BUNDLE_VERSION#v}"
	b_core="${b_v%%[-+]*}"
	case "$b_core" in
	[0-9]*.[0-9]*.[0-9]*) ;;
	*) return 0 ;;
	esac
	b_maj="${b_core%%.*}"
	b_rest="${b_core#*.}"
	b_min="${b_rest%%.*}"
	b_pat="${b_rest#*.}"
	case "$b_maj$b_min$b_pat" in *[!0-9]*) return 0 ;; esac
	[ "$b_maj" -gt 1 ] && return 0
	[ "$b_maj" -lt 1 ] && return 1
	[ "$b_min" -gt 7 ] && return 0
	[ "$b_min" -lt 7 ] && return 1
	[ "$b_pat" -ge 5 ]
}

# bundle_images_index checks the signed image id index when the bundle has one
# and keeps its ids for bundle_install_binary. Images it does not list
# (templates) are covered only by the bundle sha256.
bundle_images_index() {
	[ -f "$BUNDLE_DIR/images.json" ] || {
		! bundle_index_required || fatal "the bundle has no images.json, which every release since 1.7.5 signs, refusing the bundle"
		warn "image ids are not signed in this bundle (older release), compare the bundle sha256"
		return 0
	}
	[ -f "$BUNDLE_DIR/images.json.sigstore.json" ] || fatal "images.json has no signature bundle, refusing the bundle"
	if [ "${LEVELRAIL_BUNDLE_PREVERIFIED:-}" != "1" ]; then
		cosign_verify_blob --bundle "$BUNDLE_DIR/images.json.sigstore.json" --certificate-identity-regexp "$COSIGN_IDENTITY_REGEXP" \
			--certificate-oidc-issuer "$COSIGN_OIDC_ISSUER" "$BUNDLE_DIR/images.json" >/dev/null 2>&1 ||
			fatal "cosign could not verify images.json, refusing to install. ${OFFLINE_ROOT_HINT}"
	fi
	BUNDLE_IDX="$(awk -F'"' '/^ *"ref":/ { r = $4 } /^ *"arch":/ { a = $4 } /^ *"id":/ { i = $4 } /^ *"config":/ { print r, a, i, $4 }' "$BUNDLE_DIR/images.json")"
	[ -n "$BUNDLE_IDX" ] || fatal "images.json lists no images with a config digest, refusing the bundle"
	log "Image ids verified against the signed index."
}

# bundle_check_tags refuses an image tar that would tag any name but the
# expected one, because docker load applies the tar's own tags.
bundle_check_tags() {
	b_names="$(tar -tf "$1" 2>/dev/null | sed 's|/*$||; s|^\(\./\)*||')"
	[ "$(printf '%s\n' "$b_names" | grep -c '^manifest\.json$')" = "1" ] && [ "$(tar -tf "$1" 2>/dev/null | grep -c '^manifest\.json$')" = "1" ] ||
		fatal "image file $(basename "$1") has an ambiguous manifest.json entry, refusing to load it"
	[ "$(tar -xOf "$1" manifest.json 2>/dev/null | grep -o '"Config":' | wc -l | tr -d ' ')" = "1" ] ||
		fatal "image file $(basename "$1") needs exactly one image in its manifest.json, refusing to load it"
	b_tags="$(tar -xOf "$1" manifest.json 2>/dev/null | grep -o '"RepoTags":\[[^]]*\]' | sed 's/^"RepoTags":\[//; s/\]$//' | tr ',' '\n' | tr -d '"' | grep -v '^$' || true)"
	[ -n "$b_tags" ] || fatal "image file $(basename "$1") carries no RepoTag, refusing to load it"
	b_exp="$(printf '%s' "$2" | sed 's|^docker.io/||; s|^library/||')"
	printf '%s\n' "$b_tags" | sed 's|^docker.io/||; s|^library/||' | while read -r b_t; do
		[ "$b_t" = "$b_exp" ] || exit 1
	done || fatal "image file $(basename "$1") would tag a name other than ${2}, refusing to load it"
}

# bundle_check_all_tags checks every image for this arch ($1: manifest rows,
# $2: arch) so a bad tar is refused before the first docker load.
bundle_check_all_tags() {
	while read -r c_ref c_a _ c_f; do
		[ "$c_a" = "$2" ] || continue
		bundle_check_tags "$BUNDLE_DIR/$c_f" "$c_ref"
	done <<EOF_TAGS
$1
EOF_TAGS
}

# bundle_config_digest prints the sha256 of the config blob a saved image tar
# names, hashed from the blob itself.
bundle_config_digest() {
	b_cfg="$(tar -xOf "$1" manifest.json 2>/dev/null | grep -o '"Config":"[^"]*"' | head -n 1 | cut -d'"' -f4)"
	[ -n "$b_cfg" ] || return 1
	printf 'sha256:%s' "$(tar -xOf "$1" "$b_cfg" 2>/dev/null | sha256sum | awk '{ print $1 }')"
}

# bundle_image_id mirrors the Go side: sha256 of the comma joined layer ids.
bundle_image_id() {
	b_layers="$("$1" image inspect --format '{{json .RootFS.Layers}}' "$2" 2>/dev/null | tr -d '[]" \n')" || return 1
	[ -n "$b_layers" ] || return 1
	printf 'sha256:%s' "$(printf '%s' "$b_layers" | sha256sum | awk '{ print $1 }')"
}

# bundle_install_binary loads the images for this architecture, checks each
# against the manifest id, then copies the verified binary into place.
bundle_install_binary() {
	b_dest="$1"
	b_arch="$(bundle_arch)"
	b_ctr=docker
	[ "$RUNTIME" != "podman" ] || b_ctr=podman
	command -v "$b_ctr" >/dev/null 2>&1 ||
		fatal "${b_ctr} is not installed and an offline install cannot download it. Install it first, then run again."
	b_images="$(awk -F'"' '/^ *"ref":/ { r = $4 } /^ *"arch":/ { a = $4 } /^ *"id":/ { i = $4 } /^ *"file":/ { print r, a, i, $4 }' "$BUNDLE_DIR/manifest.json")"
	bundle_check_all_tags "$b_images" "$b_arch"
	b_loaded=0
	while read -r b_ref b_a b_id b_f; do
		[ "$b_a" = "$b_arch" ] || continue
		b_signed="$(printf '%s\n' "$BUNDLE_IDX" | awk -v r="$b_ref" -v a="$b_a" '$1 == r && $2 == a { print $3 }')"
		b_signed_cfg="$(printf '%s\n' "$BUNDLE_IDX" | awk -v r="$b_ref" -v a="$b_a" '$1 == r && $2 == a { print $4 }')"
		[ -z "$b_signed" ] || [ "$b_signed" = "$b_id" ] || fatal "image ${b_ref} has a different id in the manifest than in the signed index, refusing it"
		if [ -n "$b_signed_cfg" ]; then
			[ "$(bundle_config_digest "$BUNDLE_DIR/$b_f")" = "$b_signed_cfg" ] || fatal "image ${b_ref} has a different config than the signed index pins, refusing to load it"
		elif [ "$BUNDLE_SIG_OK" -eq 1 ] && [ -z "$BUNDLE_SHA256" ]; then
			fatal "image ${b_ref} is not in the signed index, pass the sha256 printed by bundle create as --bundle-sha256 to accept it"
		fi
		log "Loading ${b_ref}..."
		"$b_ctr" load -i "$BUNDLE_DIR/$b_f" >/dev/null || fatal "${b_ctr} load failed for ${b_f}"
		[ "$(bundle_image_id "$b_ctr" "$b_ref")" = "$b_id" ] || fatal "image ${b_ref} loaded with a different id than the manifest pins"
		b_loaded=$((b_loaded + 1))
	done <<EOF_IMAGES
$b_images
EOF_IMAGES
	[ "$b_loaded" -gt 0 ] || fatal "the bundle holds no images for ${b_arch}"
	cp "$BUNDLE_DIR/bin/levelrail-linux-${b_arch}" "$b_dest"
	VERSION="$BUNDLE_VERSION"
	[ "$BUNDLE_SIG_OK" -eq 0 ] || write_signature_pin
}

# Verified before the root check on purpose: nothing below runs on a bad bundle.
[ -z "$BUNDLE_FILE" ] || bundle_open

# A dry run only prints, so it never needs root.
NEED_ROOT=1
[ "$MODE" != "check" ] || NEED_ROOT=0
[ "$DRY_RUN" -eq 0 ] || NEED_ROOT=0
if [ "$NEED_ROOT" -eq 1 ] && [ "$(id -u)" -ne 0 ]; then
	if [ -f "$0" ]; then fatal "must run as root, e.g.: sudo sh $0"; fi
	fatal "must run as root: download install.sh from the release, verify it against checksums.txt, then run sudo sh install.sh"
fi

github_api() {
	curl -fsSL --proto "$HTTPS_ONLY" --tlsv1.2 --connect-timeout 10 --max-time 30 \
		-H "Accept: application/vnd.github+json" "https://api.github.com/repos/${REPO}/$1" 2>/dev/null
}

# list_releases prints "<tag> <prerelease> <has-asset> <created-at>" per
# release, where has-asset is 1 when the release ships asset $1. Sorted by
# created_at here because the API's own list order is not reliable.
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

# resolve_version_from_mirror reads the newest tag from <base>/latest so a
# mirror host never needs api.github.com. Downloads are still verified later.
resolve_version_from_mirror() {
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
}

# resolve_version picks the newest release on the channel that actually
# ships a binary for this architecture, skipping releases with no assets.
resolve_version() {
	if [ -n "${LEVELRAIL_VERSION:-}" ]; then
		VERSION="$LEVELRAIL_VERSION"
		return
	fi
	channel="${LEVELRAIL_CHANNEL:-}"
	case "$channel" in
	"" | stable | beta) ;;
	*) fatal "LEVELRAIL_CHANNEL must be stable or beta, got: $channel" ;;
	esac
	if [ -n "${LEVELRAIL_RELEASE_BASE_URL:-}" ]; then
		resolve_version_from_mirror
		return
	fi
	asset="levelrail-linux-${GOARCH}"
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
	[ -n "$VERSION" ] || fatal "no ${channel:-published} release ships ${asset}. Set LEVELRAIL_VERSION=vX.Y.Z to pin one, or LEVELRAIL_BINARY_URL to a binary."
	if [ -n "$newest" ] && [ "$newest" != "$VERSION" ]; then
		warn "${newest} has no ${asset} binary, installing ${VERSION} instead"
	fi
}

detect_arch() {
	arch="$(uname -m)"
	case "$arch" in
	x86_64 | amd64) GOARCH="amd64" ;;
	aarch64 | arm64) GOARCH="arm64" ;;
	*) GOARCH="" ;;
	esac
}

# port_listening reports whether anything listens on TCP port $1, read from
# /proc so it works without ss or netstat installed.
port_listening() {
	hex="$(printf ':%04X' "$1")"
	for table in /proc/net/tcp /proc/net/tcp6; do
		[ -r "$table" ] || continue
		if awk -v p="$hex" 'NR > 1 && $4 == "0A" && substr($2, length($2) - 4) == p { found = 1 } END { exit !found }' "$table"; then
			return 0
		fi
	done
	return 1
}

service_active() {
	systemctl is-active --quiet "$SERVICE_NAME" 2>/dev/null ||
		systemctl is-active --quiet "$HTTP_SOCKET_UNIT" 2>/dev/null
}

# find_free_port scans start..start+19 and prints the first port
# port_listening reports free, or nothing if all 20 are taken.
find_free_port() {
	start="$1"
	i=0
	while [ "$i" -lt 20 ]; do
		candidate=$((start + i))
		if ! port_listening "$candidate"; then
			printf '%s' "$candidate"
			return 0
		fi
		i=$((i + 1))
	done
	return 1
}

# port_holders describes who listens on TCP port $1: a Docker container
# (name and image) when one publishes it, else the process names ss reports.
# ss shows process names only to root, so this stays best effort.
port_holders() {
	found=""
	if command -v docker >/dev/null 2>&1; then
		found="$(docker ps --filter "publish=$1" --format 'container {{.Names}} (image {{.Image}})' 2>/dev/null | tr '\n' ',' | sed 's/,$//; s/,/, /g' || true)"
	fi
	if [ -z "$found" ] && command -v ss >/dev/null 2>&1; then
		found="$(ss -ltnp "sport = :$1" 2>/dev/null |
			sed -n 's/.*users:(("\([^"]*\)",pid=\([0-9]*\).*/\1 (pid \2)/p' | sort -u | tr '\n' ',' | sed 's/,$//; s/,/, /g' || true)"
	fi
	[ -n "$found" ] || found="an unidentified process (run as root with ss installed to see which)"
	printf '%s' "$found"
}

valid_port() {
	case "$1" in
	'' | *[!0-9]*) return 1 ;;
	esac
	[ "$1" -ge 1 ] && [ "$1" -le 65535 ]
}

# unit_env prints the last Environment=KEY=value from unit file $1.
unit_env() {
	[ -r "$1" ] || return 0
	sed -n 's/^Environment="\{0,1\}'"$2"'=\([^"]*\)"\{0,1\}$/\1/p' "$1" | tail -n 1
}

# setting reads KEY from the drop-in first, then from the main unit, where
# installs made before the drop-in existed keep their values.
setting() {
	v="$(unit_env "$DROPIN_PATH" "$1")"
	[ -n "$v" ] || v="$(unit_env "$UNIT_PATH" "$1")"
	printf '%s' "$v"
}

# load_settings reads back what an earlier install chose. Flags and env win.
load_settings() {
	v="$(setting APP_INGRESS_HTTP_ADDR)"
	if [ "$HTTP_PORT_PINNED" -eq 0 ] && valid_port "${v##*:}"; then HTTP_PORT="${v##*:}"; fi
	v="$(setting APP_INGRESS_HTTPS_ADDR)"
	if [ "$HTTPS_PORT_PINNED" -eq 0 ] && valid_port "${v##*:}"; then HTTPS_PORT="${v##*:}"; fi
	v="$(setting APP_HTTP_ADDR)"
	if [ "$DASHBOARD_PORT_PINNED" -eq 0 ] && valid_port "${v##*:}"; then DASHBOARD_PORT="${v##*:}"; fi
	case "${v%:*}" in
	127.0.0.1 | localhost) DASHBOARD_BIND="127.0.0.1" ;;
	esac
	if [ "$PUBLIC_HOST_PINNED" -eq 0 ]; then
		v="$(setting APP_PUBLIC_HOST)"
		case "$v" in
		*[!A-Za-z0-9.:-]*) ;;
		*) PUBLIC_HOST="$v" ;;
		esac
	fi
	if [ "$PROFILE_PINNED" -eq 0 ]; then
		v="$(setting APP_SERVER_PROFILE)"
		case "$v" in
		minimal | standard | suite) SERVER_PROFILE="$v" ;;
		esac
	fi
	if [ "$REGISTRY_MIRROR_PINNED" -eq 0 ]; then
		v="$(setting APP_REGISTRY_MIRROR_PREFIX)"
		case "$v" in
		*[!A-Za-z0-9._/:-]*) ;;
		*) REGISTRY_MIRROR="$v" ;;
		esac
	fi
	# An earlier Podman install keeps its runtime across upgrades.
	v="$(setting APP_CONTAINER_RUNTIME_SOCKET)"
	case "$v" in
	*podman*)
		case "$v" in
		*[!A-Za-z0-9/._:-]*) ;;
		*)
			if [ "$RUNTIME_PINNED" -eq 0 ]; then
				RUNTIME="podman"
				[ -n "${LEVELRAIL_PODMAN_SOCKET:-}" ] || PODMAN_SOCKET="$v"
			fi
			;;
		esac
		;;
	esac
	if [ "$DASHBOARD_BIND" = "127.0.0.1" ] && [ "$HTTP_PORT" != "80" ] && [ "$HTTPS_PORT" != "443" ]; then
		COEXIST_ACTIVE=1
	fi
}

# apply_coexist moves ingress off 80/443 (unless a port was set explicitly)
# and binds the dashboard to loopback, the safe default behind another proxy.
apply_coexist() {
	if [ "$HTTP_PORT_PINNED" -eq 0 ] && [ "$HTTP_PORT" = "80" ]; then HTTP_PORT="$COEXIST_HTTP_PORT"; fi
	if [ "$HTTPS_PORT_PINNED" -eq 0 ] && [ "$HTTPS_PORT" = "443" ]; then HTTPS_PORT="$COEXIST_HTTPS_PORT"; fi
	DASHBOARD_BIND="127.0.0.1"
	COEXIST_ACTIVE=1
	SETTINGS_CHANGED=1
}

# offer_coexist handles ports 80/443 held by something else: it names the
# holder and switches to coexist mode by itself, because the only other
# outcomes are a failed install or a Levelrail that fights your proxy for the
# ports. --no-coexist (LEVELRAIL_COEXIST=0) keeps the old failing preflight.
offer_coexist() {
	if [ "$COEXIST" -eq 1 ]; then
		apply_coexist
	else
		[ "$HTTP_PORT_PINNED" -eq 0 ] && [ "$HTTPS_PORT_PINNED" -eq 0 ] || return 0
		[ "$COEXIST_ACTIVE" -eq 0 ] || return 0
		taken=""
		for port in "$HTTP_PORT" "$HTTPS_PORT"; do
			if port_listening "$port" && ! service_active; then taken="$taken $port"; fi
		done
		[ -n "$taken" ] || return 0
		log "Ports${taken} are already in use on this server:"
		for port in $taken; do log "  ${port}: $(port_holders "$port")"; done
		if [ "$NO_COEXIST" -eq 1 ]; then
			log "Not switching to coexist mode (--no-coexist). Re-run without it to run behind that service."
			return 0
		fi
		if [ "$MODE" = "check" ]; then verb="Would switch"; else verb="Switching"; fi
		log "${verb} to coexist mode: ingress on ${COEXIST_HTTP_PORT}/${COEXIST_HTTPS_PORT}, dashboard on loopback only,"
		log "and your existing proxy forwards your domains to it (no automatic TLS from Levelrail then)."
		apply_coexist
	fi
	service_active && return 0
	if port_listening "$HTTP_PORT" && free="$(find_free_port "$HTTP_PORT")"; then
		warn "port ${HTTP_PORT} is also taken, using ${free} for ingress HTTP instead"
		HTTP_PORT="$free"
		SETTINGS_CHANGED=1
	fi
	if port_listening "$HTTPS_PORT" && free="$(find_free_port "$HTTPS_PORT")"; then
		warn "port ${HTTPS_PORT} is also taken, using ${free} for ingress HTTPS instead"
		HTTPS_PORT="$free"
		SETTINGS_CHANGED=1
	fi
}

SUPPORTED_HOSTS="Supported hosts: Linux (x86_64 or aarch64) with systemd, such as Ubuntu, Debian, Fedora and the RHEL family. OpenRC (Alpine) and Docker-only hosts are not supported."

# require_curl is checked even with --force: every later step downloads with it.
require_curl() {
	command -v curl >/dev/null 2>&1 ||
		fatal "curl is required and not installed. Install it first (apt-get install -y curl, dnf install -y curl) and re-run."
}

PREFLIGHT_FAILS=0
row() {
	printf '  %-10s %-5s %s\n' "$1" "$2" "$3"
	[ "$2" != "FAIL" ] || PREFLIGHT_FAILS=$((PREFLIGHT_FAILS + 1))
}

docker_major() {
	v="$(docker version --format '{{.Server.Version}}' 2>/dev/null || true)"
	[ -n "$v" ] || v="$(docker --version 2>/dev/null | sed -E 's/^[^0-9]*([0-9]+).*/\1/' || true)"
	printf '%s' "${v%%.*}"
}

first_existing_dir() {
	d="$1"
	while [ ! -d "$d" ]; do d="$(dirname "$d")"; done
	printf '%s' "$d"
}

# docker_works is true for a Docker engine that answers, not a podman-docker shim.
docker_works() {
	command -v docker >/dev/null 2>&1 || return 1
	if docker --version 2>&1 | grep -qi podman; then return 1; fi
	docker info >/dev/null 2>&1
}

podman_works() {
	command -v podman >/dev/null 2>&1 && podman info >/dev/null 2>&1
}

podman_rootless() {
	[ "$(podman info --format '{{.Host.Security.Rootless}}' 2>/dev/null)" = "true" ]
}

podman_version() {
	podman --version 2>/dev/null | sed -E 's/^[^0-9]*([0-9][0-9.]*).*/\1/'
}

PODMAN_INSTALL_HINT="apt install podman (Debian, Ubuntu) or dnf install podman (Fedora, RHEL family)"

# resolve_runtime picks docker or podman. It never installs Podman, and it
# only falls back to installing Docker when the choice allows it.
resolve_runtime() {
	[ -z "$RUNTIME" ] || [ "$RUNTIME_PINNED" -eq 1 ] || return 0
	case "$RUNTIME_CHOICE" in
	docker) RUNTIME="docker" ;;
	podman) RUNTIME="podman" ;;
	existing | auto)
		if docker_works; then
			RUNTIME="docker"
		elif podman_works; then
			RUNTIME="podman"
		elif [ "$RUNTIME_CHOICE" = "existing" ]; then
			RUNTIME="none"
		else
			RUNTIME="docker"
		fi
		;;
	esac
}

# runtime_rows reports the detected runtime and how well it is supported.
runtime_rows() {
	docs="https://docs.levelrail.com/container-runtimes"
	case "$RUNTIME" in
	podman)
		if ! command -v podman >/dev/null 2>&1; then
			row runtime FAIL "podman not found. The installer never installs Podman: ${PODMAN_INSTALL_HINT}, or use --runtime docker"
			return 0
		fi
		mode="rootful"
		if podman_rootless; then mode="rootless"; fi
		row runtime warn "Podman $(podman_version) (${mode}): best-effort, source builds need BuildKit inside dockerd, see ${docs}"
		if [ "$mode" = "rootless" ]; then
			row podman-mode warn "rootless Podman cannot publish ports below 1024, and its socket is per user: systemctl --user enable --now podman.socket && loginctl enable-linger <user>"
		fi
		log "  Image and compose deploys are expected to work; Dockerfile and Railpack source builds are not verified on Podman yet."
		;;
	none)
		row runtime FAIL "--runtime existing found no working Docker or Podman. Start one, or use --runtime docker to install Docker"
		;;
	*)
		if ! command -v docker >/dev/null 2>&1; then
			row runtime ok "Docker will be installed via get.docker.com: supported"
		elif docker_rootless; then
			row runtime warn "Docker $(docker_major) (rootless): best-effort, source builds need BuildKit inside dockerd and ports below 1024 need a sysctl, see ${docs}"
		else
			row runtime ok "Docker $(docker_major) (rootful): supported"
		fi
		;;
	esac
}

# docker_rootless is true when the daemon reports rootless mode.
docker_rootless() {
	docker info --format '{{.SecurityOptions}}' 2>/dev/null | grep -q 'name=rootless'
}

# docker_tcp_exposed is true when something listens on 2375 (the unencrypted
# Docker API) on an address other than loopback.
docker_tcp_exposed() {
	port_listening 2375 || return 1
	if command -v ss >/dev/null 2>&1; then
		ss -ltnH "sport = :2375" 2>/dev/null | awk '{ print $4 }' | grep -vqE '^(127\.|\[::1\])'
	else
		return 0
	fi
}

# firewall_blocks prints a fix when an active ufw or firewalld does not allow
# ports 80 and 443, and nothing otherwise.
firewall_blocks() {
	if command -v ufw >/dev/null 2>&1; then
		st="$(ufw status 2>/dev/null || true)"
		case "$st" in
		*"Status: active"*)
			missing=""
			for p in 80 443; do
				printf '%s\n' "$st" | grep -Eq "^(${p}(/tcp)?|Nginx Full|Apache Full|WWW Full)[[:space:]].*ALLOW" || missing="$missing $p"
			done
			[ -z "$missing" ] || printf 'ufw is active and does not allow port(s)%s: sudo ufw allow 80/tcp && sudo ufw allow 443/tcp' "$missing"
			return 0
			;;
		esac
	elif command -v firewall-cmd >/dev/null 2>&1 && firewall-cmd --state >/dev/null 2>&1; then
		svc="$(firewall-cmd --list-services 2>/dev/null) $(firewall-cmd --list-ports 2>/dev/null)"
		case "$svc" in
		*http*https* | *443/tcp*80/tcp* | *80/tcp*443/tcp*) ;;
		*) printf 'firewalld is active and does not list http and https: sudo firewall-cmd --permanent --add-service=http --add-service=https && sudo firewall-cmd --reload' ;;
		esac
	fi
	return 0
}

# preflight_environment adds the checks that are about the surroundings:
# Docker isolation and exposure, the firewall, and the DNS of --domain.
preflight_environment() {
	if [ "$RUNTIME" = "docker" ] && command -v docker >/dev/null 2>&1; then
		if docker_rootless; then
			row docker-mode warn "rootless Docker cannot publish ports 80/443 until net.ipv4.ip_unprivileged_port_start=80 is set"
		fi
		sock=/var/run/docker.sock
		if [ -S "$sock" ]; then
			perm="$(stat -c %a "$sock" 2>/dev/null || true)"
			case "${perm#"${perm%?}"}" in
			2 | 3 | 6 | 7) row docker-socket warn "${sock} is writable by every local user (mode ${perm}), which is root on this host: chmod 660 ${sock}" ;;
			esac
		fi
	fi
	if docker_tcp_exposed; then
		row docker-api FAIL "the Docker API listens on a network address without TLS (port 2375): anyone who reaches it owns this server. Remove the tcp:// host from the daemon settings"
	fi
	fw="$(firewall_blocks)"
	if [ -n "$fw" ]; then row firewall warn "$fw"; fi
	if [ -n "$DOMAIN_HINT" ]; then
		resolved="$(getent ahostsv4 "$DOMAIN_HINT" 2>/dev/null | awk '{ print $1 }' | sort -u | tr '\n' ' ' | sed 's/ $//')"
		if [ -z "$resolved" ]; then
			row dns warn "${DOMAIN_HINT} does not resolve: create an A record pointing at this server's public IPv4 address"
		else
			here=0
			for ip in $(local_ips); do
				case " $resolved " in *" $ip "*) here=1 ;; esac
			done
			if [ "$here" -eq 1 ]; then
				row dns ok "${DOMAIN_HINT} points at this server (${resolved})"
			else
				row dns warn "${DOMAIN_HINT} resolves to ${resolved}, which is not an address on this server (fine behind NAT or a load balancer)"
			fi
		fi
	fi
}

preflight() {
	log "Preflight checks:"
	if [ "$(id -u)" -eq 0 ]; then
		row root ok "running as root"
	else
		row root warn "not root, so process names of port holders may be hidden (re-run with sudo for full detail)"
	fi

	detect_arch
	if [ -n "$GOARCH" ]; then row arch ok "$(uname -m)"; else row arch FAIL "$(uname -m) (supported: x86_64, aarch64)"; fi

	os="$(uname -s)"
	distro=""
	# shellcheck disable=SC1091
	if [ -r /etc/os-release ]; then distro="$(. /etc/os-release && printf '%s' "${PRETTY_NAME:-}")"; fi
	if [ "$os" = "Linux" ]; then row os ok "${distro:-Linux}"; else row os FAIL "$os (Linux only)"; fi

	if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
		row systemd ok "running"
	else
		row systemd FAIL "systemd is required as the init system (OpenRC and Alpine are not supported)"
	fi

	if command -v curl >/dev/null 2>&1; then row curl ok "found"; else row curl FAIL "curl is required: apt-get install -y curl or dnf install -y curl"; fi

	# Read-only reachability probe of the release host. A miss is only a warning,
	# because an offline bundle install needs no network.
	if [ -z "$BUNDLE_FILE" ] && command -v curl >/dev/null 2>&1; then
		out_base="${LEVELRAIL_RELEASE_BASE_URL:-https://github.com/${REPO}/releases}"
		if curl -fsSI --proto "$HTTPS_ONLY" --connect-timeout 5 --max-time 10 -o /dev/null "$out_base" 2>/dev/null; then
			row outbound ok "release host reachable"
		else
			row outbound warn "release host not reachable, an online install will fail: use an offline bundle (levelrail-cli bundle create) or set LEVELRAIL_RELEASE_BASE_URL to a mirror"
		fi
	fi

	resolve_runtime
	runtime_rows
	if [ "$RUNTIME" != "docker" ]; then
		:
	elif command -v docker >/dev/null 2>&1; then
		major="$(docker_major)"
		case "$major" in
		'' | *[!0-9]*) row docker warn "installed, version unknown" ;;
		*) if [ "$major" -ge "$MIN_DOCKER_MAJOR" ]; then row docker ok "version $major"; else row docker FAIL "version $major, need >= $MIN_DOCKER_MAJOR: upgrade Docker, or lower LEVELRAIL_MIN_DOCKER_MAJOR"; fi ;;
		esac
	else
		row docker ok "not found, will install via get.docker.com"
	fi

	mem_kb="$(awk '/^MemTotal:/ { print $2 }' /proc/meminfo 2>/dev/null || echo 0)"
	mem_mb=$((${mem_kb:-0} / 1024))
	if [ "$mem_mb" -ge "$MIN_RAM_MB" ]; then row ram ok "${mem_mb} MB"; else row ram warn "${mem_mb} MB, ${MIN_RAM_MB} MB or more recommended"; fi
	if [ -z "$SERVER_PROFILE" ] && [ "$mem_mb" -gt 0 ] && [ "$mem_mb" -lt "$LOW_RAM_MB" ]; then
		row profile ok "standard. This machine has little memory: re-run with --profile minimal for the lightest install"
	fi

	disk_dir="$(first_existing_dir "$DATA_DIR")"
	free_kb="$(df -Pk "$disk_dir" 2>/dev/null | awk 'NR == 2 { print $4 }')"
	free_gb=$((${free_kb:-0} / 1024 / 1024))
	if [ "$free_gb" -ge "$MIN_DISK_GB" ]; then row disk ok "${free_gb} GB free on ${disk_dir}"; else row disk FAIL "${free_gb} GB free on ${disk_dir}, need ${MIN_DISK_GB} GB"; fi

	offer_coexist
	for port in "$HTTP_PORT" "$HTTPS_PORT"; do
		if ! port_listening "$port"; then
			row "port $port" ok "free"
		elif service_active; then
			row "port $port" ok "held by ${SERVICE_NAME} itself (already installed)"
		else
			row "port $port" FAIL "already in use by $(port_holders "$port"). Automatic TLS needs 80/443. Re-run with --coexist to run behind it, or set LEVELRAIL_HTTP_PORT/LEVELRAIL_HTTPS_PORT to pick other ports (accepting that automatic ACME certs won't work)"
		fi
	done

	if ! port_listening "$DASHBOARD_PORT"; then
		row "port $DASHBOARD_PORT" ok "free"
	elif service_active; then
		row "port $DASHBOARD_PORT" ok "held by ${SERVICE_NAME} itself (already installed)"
	elif [ "$DASHBOARD_PORT_PINNED" -eq 0 ] && free_port="$(find_free_port "$DASHBOARD_PORT")"; then
		row "port $DASHBOARD_PORT" ok "taken, using $free_port instead"
		DASHBOARD_PORT="$free_port"
		SETTINGS_CHANGED=1
	else
		row "port $DASHBOARD_PORT" FAIL "already in use by another process"
	fi

	preflight_environment
	[ "$MODE" != "check" ] || return 0

	require_curl
	if [ "$PREFLIGHT_FAILS" -gt 0 ]; then
		log "$SUPPORTED_HOSTS"
		[ "$FORCE" -eq 1 ] || fatal "${PREFLIGHT_FAILS} preflight check(s) failed. Fix them, or re-run with --force to continue anyway."
		warn "${PREFLIGHT_FAILS} preflight check(s) failed, continuing because of --force"
	fi
	[ -n "$GOARCH" ] || fatal "cannot continue on an unsupported architecture"
}

# ensure_podman wires the Docker-compatible API socket of an existing Podman.
# Rootless sockets are per user, so only the rootful one is enabled here.
ensure_podman() {
	command -v podman >/dev/null 2>&1 || fatal "podman not found. The installer never installs Podman: ${PODMAN_INSTALL_HINT}, or use --runtime docker"
	if podman_rootless; then
		fatal "podman runs rootless for this user. Run as that user: systemctl --user enable --now podman.socket && loginctl enable-linger \$USER, then point APP_CONTAINER_RUNTIME_SOCKET at the user socket"
	fi
	systemctl enable --now podman.socket
	if [ ! -S "${PODMAN_SOCKET#unix://}" ]; then
		warn "${PODMAN_SOCKET} is not there yet. Check: systemctl status podman.socket"
	fi
}

ensure_runtime() {
	case "$RUNTIME" in
	podman) ensure_podman ;;
	none) fatal "--runtime existing found no working Docker or Podman" ;;
	*) ensure_docker ;;
	esac
}

ensure_docker() {
	if ! command -v docker >/dev/null 2>&1; then
		[ "$OFFLINE" -eq 0 ] || fatal "docker is not installed and an offline install cannot download it. Install Docker first, then run again."
		log "Installing Docker via get.docker.com..."
		curl -fsSL --proto "$HTTPS_ONLY" --tlsv1.2 --connect-timeout 10 --max-time 120 https://get.docker.com | sh -s -- ${DOCKER_MIRROR:+--mirror "$DOCKER_MIRROR"}
	fi
	systemctl enable --now docker
}

SAME_BINARY=0
fetch_binary() {
	dest="$1"
	if [ -n "$BUNDLE_FILE" ]; then
		bundle_install_binary "$dest"
		return
	fi
	if [ -n "${LEVELRAIL_BINARY_FILE:-}" ]; then
		[ -f "$LEVELRAIL_BINARY_FILE" ] || fatal "LEVELRAIL_BINARY_FILE not found: $LEVELRAIL_BINARY_FILE"
		log "Using local binary ${LEVELRAIL_BINARY_FILE}."
		warn "a local binary is not checksum or signature verified"
		cp "$LEVELRAIL_BINARY_FILE" "$dest"
		VERSION="${LEVELRAIL_VERSION:-local build}"
		return
	fi
	if [ -n "${LEVELRAIL_BINARY_URL:-}" ]; then
		case "$LEVELRAIL_BINARY_URL" in
		https://*) url_proto="$HTTPS_ONLY" ;;
		http://*)
			[ "${LEVELRAIL_INSECURE_MIRROR:-}" = "1" ] || fatal "LEVELRAIL_BINARY_URL must be https (LEVELRAIL_INSECURE_MIRROR=1 allows http for tests)"
			url_proto="=http"
			;;
		*) fatal "LEVELRAIL_BINARY_URL must start with https:// (use LEVELRAIL_BINARY_FILE for a local file)" ;;
		esac
		url_sha="$(printf '%s' "${LEVELRAIL_BINARY_SHA256:-}" | tr 'A-F' 'a-f')"
		[ -n "$url_sha" ] || fatal "LEVELRAIL_BINARY_URL needs LEVELRAIL_BINARY_SHA256, the sha256 of that binary"
		log "Downloading ${LEVELRAIL_BINARY_URL}..."
		curl -fsSL --proto "$url_proto" --tlsv1.2 --connect-timeout 10 --max-time 300 -o "$dest" "$LEVELRAIL_BINARY_URL" || fatal "download failed: $LEVELRAIL_BINARY_URL"
		url_actual="$(sha256sum "$dest" | awk '{ print $1 }')"
		[ "$url_sha" = "$url_actual" ] || fatal "checksum mismatch for LEVELRAIL_BINARY_URL: expected ${url_sha}, got ${url_actual}"
		VERSION="${LEVELRAIL_VERSION:-custom build}"
		return
	fi

	if signature_pinned && [ "$VERIFY_MODE" = "off" ]; then
		warn "APP_INSTALL_VERIFY=off overrides the signature pin (${SIGNATURE_PIN}): this release is installed without a signature check"
	fi
	cosign_strictness=""
	! signature_pinned || cosign_strictness="strict"
	[ "$NO_COSIGN" -eq 1 ] || [ "$VERIFY_MODE" = "off" ] || ensure_cosign "$cosign_strictness"
	resolve_version
	asset="levelrail-linux-${GOARCH}"
	# Ordered sources: the operator mirror, GitHub, the npm package, then a
	# second git host. Only a network failure moves to the next one.
	sources=""
	[ -z "${LEVELRAIL_RELEASE_BASE_URL:-}" ] || sources="$(mirror_release_base)"
	if [ -z "${LEVELRAIL_RELEASE_BASE_URL:-}" ] || [ "${LEVELRAIL_SOURCE_FALLBACK:-}" = "1" ]; then
		sources="${sources} https://github.com/${REPO}/releases/download/${VERSION} npm:"
		[ -z "${LEVELRAIL_FALLBACK_RELEASE_BASE_URL:-}" ] || sources="${sources} ${LEVELRAIL_FALLBACK_RELEASE_BASE_URL%/}/${VERSION}"
	fi
	SOURCE_INDEX=0
	for src in $sources; do
		if fetch_from_source "$src" "$dest"; then
			return
		fi
		warn "source ${src} was unreachable, trying the next one"
		SOURCE_INDEX=$((SOURCE_INDEX + 1))
	done
	fatal "download failed from every source (${sources}). The release may not ship this binary; pick another with LEVELRAIL_VERSION, or set LEVELRAIL_RELEASE_BASE_URL to a mirror."
}

# A mirror uses the documented <base>/<tag>/<asset> layout; a flat <base>/<asset> still works.
mirror_release_base() {
	mb="${LEVELRAIL_RELEASE_BASE_URL%/}"
	mb_proto="$HTTPS_ONLY"
	case "$mb" in
	http://*) [ "${LEVELRAIL_INSECURE_MIRROR:-}" != "1" ] || mb_proto="=http" ;;
	esac
	if curl -fsSL --proto "$mb_proto" --tlsv1.2 --connect-timeout 10 --max-time 60 -o /dev/null "${mb}/${VERSION}/checksums.txt" 2>/dev/null; then
		printf '%s/%s' "$mb" "$VERSION"
	else
		printf '%s' "$mb"
	fi
}

# npm_source_dir unpacks the release's npm platform package into $1 and prints
# nothing; it fails only on a network or integrity problem with the tarball
# transport (the sha512 the registry publishes), never on release verification.
npm_source_dir() {
	n_reg="${LEVELRAIL_NPM_REGISTRY:-https://registry.npmjs.org}"
	n_meta="$(curl -fsSL --proto '=https' --tlsv1.2 --connect-timeout 10 --max-time 60 \
		"${n_reg%/}/levelrail-server-linux-${GOARCH}/${VERSION#v}" 2>/dev/null)" || {
		n_code="$(curl -s -o /dev/null -w '%{http_code}' --proto '=https' --tlsv1.2 --connect-timeout 10 --max-time 30 "${n_reg%/}/levelrail-server-linux-${GOARCH}/${VERSION#v}" 2>/dev/null || true)"
		case "$n_code" in
		404) warn "npm: package levelrail-server-linux-${GOARCH}@${VERSION#v} was not found on ${n_reg}" ;;
		000 | "") warn "npm: ${n_reg} is unreachable (network or DNS)" ;;
		*) warn "npm: ${n_reg} answered HTTP ${n_code} for levelrail-server-linux-${GOARCH}@${VERSION#v}" ;;
		esac
		return 1
	}
	n_want="$(printf '%s' "$n_meta" | sed -n 's/.*"integrity": *"sha512-\([A-Za-z0-9+\/=]*\)".*/\1/p' | head -n 1)"
	n_url="$(printf '%s' "$n_meta" | sed -n 's/.*"tarball": *"\([^"]*\)".*/\1/p' | head -n 1)"
	case "$n_url" in https://*) ;; *) warn "npm: the registry metadata has no https tarball url" && return 1 ;; esac
	[ -n "$n_want" ] || { warn "npm: the registry metadata has no integrity value" && return 1; }
	curl -fsSL --proto '=https' --tlsv1.2 --connect-timeout 10 --max-time 600 -o "$1/pkg.tgz" "$n_url" 2>/dev/null || { warn "npm: the tarball download failed (unreachable)" && return 1; }
	[ "$(openssl dgst -sha512 -binary "$1/pkg.tgz" | openssl base64 -A)" = "$n_want" ] || { warn "npm: the tarball integrity does not match the registry value" && return 1; }
	tar -xzf "$1/pkg.tgz" -C "$1" --strip-components=1 2>/dev/null || { warn "npm: the tarball could not be unpacked" && return 1; }
	[ -s "$1/${asset}" ] && [ -s "$1/checksums.txt" ] || { warn "npm: the package does not contain ${asset} and checksums.txt" && return 1; }
}

# fetch_from_source downloads checksums.txt, verifies the signature and then
# the binary from one source ($1: https base, or "npm:"). It returns 1 only
# when the source cannot be reached; every verification failure is fatal.
fetch_from_source() {
	base_url="$1"
	dest="$2"
	proto="$HTTPS_ONLY"
	case "$base_url" in
	npm:)
		npm_tmp="${dest}.npm"
		rm -rf "$npm_tmp"
		mkdir -p "$npm_tmp"
		npm_source_dir "$npm_tmp" || return 1
		base_url="file://${npm_tmp}"
		proto="=file"
		src_label="the npm registry"
		;;
	https://*) src_label="$base_url" ;;
	http://*)
		[ "${LEVELRAIL_INSECURE_MIRROR:-}" = "1" ] || fatal "LEVELRAIL_RELEASE_BASE_URL must be https (LEVELRAIL_INSECURE_MIRROR=1 allows http for tests)"
		proto="=http"
		src_label="$base_url"
		;;
	*) fatal "LEVELRAIL_RELEASE_BASE_URL must start with https://" ;;
	esac
	sums="${dest}.checksums"
	expected=""
	have_sums=0
	if curl -fsSL --proto "$proto" --tlsv1.2 --connect-timeout 10 --max-time 60 -o "$sums" "${base_url}/checksums.txt" 2>/dev/null; then
		have_sums=1
		verify_signature "$sums" "$base_url" "$proto"
		expected="$(grep " ${asset}\$" "$sums" | awk '{ print $1 }')"
	fi
	if [ -n "$expected" ] && [ -f "$BIN_PATH" ] && [ "$(sha256sum "$BIN_PATH" | awk '{ print $1 }')" = "$expected" ]; then
		log "${VERSION} is already installed and its checksum matches, skipping the download."
		cp "$BIN_PATH" "$dest"
		SAME_BINARY=1
		return 0
	fi
	log "Downloading ${asset} ${VERSION} from ${src_label}..."
	curl -fsSL --proto "$proto" --tlsv1.2 --connect-timeout 10 --max-time 300 -o "$dest" "${base_url}/${asset}" || return 1
	if [ "$have_sums" -eq 0 ] && [ "$VERIFY_MODE" = "auto" ] && [ "${SOURCE_INDEX:-0}" -gt 0 ]; then
		fatal "no checksums.txt from ${src_label}, and a fallback source must be verified"
	elif [ "$have_sums" -eq 0 ]; then
		checksum_unavailable "no checksums.txt published for ${VERSION}"
	elif [ -n "$expected" ]; then
		actual="$(sha256sum "$dest" | awk '{ print $1 }')"
		[ "$expected" = "$actual" ] || fatal "checksum mismatch for ${asset}: expected ${expected}, got ${actual}"
		log "Checksum verified (source: ${src_label})."
	else
		checksum_unavailable "${asset} is not listed in checksums.txt for ${VERSION}"
	fi
}

# ensure_cosign installs the pinned cosign release when none is on PATH, so
# the release signature can be checked. Unless $1 is "strict" a failure only
# warns: the SHA-256 checksum is still verified and the install carries on.
ensure_cosign() {
	strict="${1:-}"
	if command -v cosign >/dev/null 2>&1; then
		log "cosign already installed ($(command -v cosign))."
		return 0
	fi
	cosign_url="${LEVELRAIL_COSIGN_URL:-}"
	cosign_proto="$HTTPS_ONLY"
	if [ -n "$cosign_url" ]; then
		cosign_sha="${LEVELRAIL_COSIGN_SHA256:-}"
		if [ -z "$cosign_sha" ]; then
			cosign_unavailable "$strict" "LEVELRAIL_COSIGN_URL needs LEVELRAIL_COSIGN_SHA256"
			return 0
		fi
		case "$cosign_url" in
		https://*) ;;
		http://*)
			if [ "${LEVELRAIL_INSECURE_MIRROR:-}" != "1" ]; then
				cosign_unavailable "$strict" "LEVELRAIL_COSIGN_URL must be https"
				return 0
			fi
			cosign_proto="=http"
			;;
		*)
			cosign_unavailable "$strict" "LEVELRAIL_COSIGN_URL must start with https://"
			return 0
			;;
		esac
	else
		case "$GOARCH" in
		amd64) cosign_sha="$COSIGN_SHA256_AMD64" ;;
		arm64) cosign_sha="$COSIGN_SHA256_ARM64" ;;
		*)
			cosign_unavailable "$strict" "no pinned cosign for $(uname -m)"
			return 0
			;;
		esac
		cosign_url="https://github.com/sigstore/cosign/releases/download/${COSIGN_VERSION}/cosign-linux-${GOARCH}"
	fi
	cosign_tmp="$(mktemp)"
	log "Installing cosign ${COSIGN_VERSION} to ${COSIGN_BIN}..."
	if ! curl -fsSL --proto "$cosign_proto" --tlsv1.2 --connect-timeout 10 --max-time 120 -o "$cosign_tmp" "$cosign_url" 2>/dev/null; then
		rm -f "$cosign_tmp"
		cosign_unavailable "$strict" "could not download cosign from ${cosign_url}"
		return 0
	fi
	cosign_actual="$(sha256sum "$cosign_tmp" | awk '{ print $1 }')"
	if [ "$cosign_actual" != "$cosign_sha" ]; then
		rm -f "$cosign_tmp"
		cosign_unavailable "$strict" "cosign checksum mismatch: expected ${cosign_sha}, got ${cosign_actual}"
		return 0
	fi
	if ! install -m 0755 "$cosign_tmp" "$COSIGN_BIN" 2>/dev/null; then
		rm -f "$cosign_tmp"
		cosign_unavailable "$strict" "could not write ${COSIGN_BIN}"
		return 0
	fi
	rm -f "$cosign_tmp"
	: >"$COSIGN_MARK" 2>/dev/null || true
	log "Installed cosign ${COSIGN_VERSION}."
}

cosign_unavailable() {
	if [ "$1" = "strict" ]; then
		fatal "$2"
	fi
	warn "$2. Continuing with SHA-256 checksum verification only (LEVELRAIL_NO_COSIGN=1 skips this step)."
}

write_signature_pin() {
	signature_pinned && return 0
	mkdir -p "$DATA_DIR"
	pin_tmp="${SIGNATURE_PIN}.tmp.$$"
	printf 'version=%s\nverified_at=%s\n' "$VERSION" "$(date -u +%Y-%m-%dT%H:%M:%SZ)" >"$pin_tmp"
	chmod 0644 "$pin_tmp"
	mv -f "$pin_tmp" "$SIGNATURE_PIN"
	log "This host now only accepts signed releases (${SIGNATURE_PIN})."
}

# True when VERSION must ship a signature: a plain x.y.z at or above SIGNED_FROM,
# or any tag a mirror chose for us (it could name an old one to skip the check).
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

# verify_signature checks the cosign keyless bundle over checksums.txt. A
# failed verification or a signed-era release without a bundle is fatal; a
# missing cosign is tolerated in auto mode on a host that never verified one.
verify_signature() {
	sums="$1"
	base_url="$2"
	proto="$3"
	[ "$VERIFY_MODE" != "off" ] || return 0
	# A fallback source is a weaker channel, so auto mode holds it to require.
	mode="$VERIFY_MODE"
	[ "$mode" != "auto" ] || [ "${SOURCE_INDEX:-0}" -eq 0 ] || mode="require"
	if ! command -v cosign >/dev/null 2>&1; then
		signature_unavailable "cosign is not installed"
		[ "$mode" != "require" ] || fatal "APP_INSTALL_VERIFY=require but cosign is not installed. Install it from https://docs.sigstore.dev/cosign/system_config/installation/ or unset APP_INSTALL_VERIFY."
	fi
	bundle="${sums}.sigstore.json"
	if ! curl -fsSL --proto "$proto" --tlsv1.2 --connect-timeout 10 --max-time 60 -o "$bundle" "${base_url}/checksums.txt.sigstore.json" 2>/dev/null; then
		signature_unavailable "${VERSION} publishes no checksums.txt.sigstore.json"
		[ "$mode" != "require" ] || fatal "a signature is required for ${src_label} but ${VERSION} publishes no checksums.txt.sigstore.json there"
		if mirror_without_cosign; then
			warn_mirror_unverified
			return 0
		fi
		! release_needs_signature ||
			fatal "${VERSION} should publish checksums.txt.sigstore.json but ${src_label:-${base_url}} does not serve it, refusing to install. Retry, add the file to your mirror, or override with APP_INSTALL_VERIFY=off (checksum only)."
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
	cosign_verify_blob --bundle "$bundle" \
		--certificate-identity-regexp "$COSIGN_IDENTITY_REGEXP" \
		--certificate-oidc-issuer "$COSIGN_OIDC_ISSUER" "$sums" >/dev/null 2>&1 ||
		fatal "cosign signature verification of checksums.txt failed for ${VERSION}, refusing to install. ${OFFLINE_ROOT_HINT}"
	log "Signature verified (cosign, keyless)."
	write_signature_pin
}

checksum_unavailable() {
	[ "$VERIFY_MODE" = "off" ] || signature_unavailable "$1"
	if [ "$VERIFY_MODE" = "require" ]; then
		fatal "$1, and APP_INSTALL_VERIFY=require does not allow an unverified install"
	fi
	if [ "${LEVELRAIL_SKIP_CHECKSUM:-}" = "1" ]; then
		warn "$1, skipping verification because LEVELRAIL_SKIP_CHECKSUM=1"
		return 0
	fi
	fatal "$1, refusing to install an unverified binary. Pick another release with LEVELRAIL_VERSION, or set LEVELRAIL_SKIP_CHECKSUM=1 to install without verification."
}

# supports_retain is true when the binary at $1 has the retain subcommand. It
# greps for the usage text rather than running the binary: an older release
# would ignore an unknown argument and start serving.
supports_retain() {
	[ -f "$1" ] && grep -aq 'retain --version <tag> --file <binary>' "$1"
}

# retain_releases keeps the previous and the new binary for rollback. It never
# fails an install: rollback is a convenience, not a precondition.
retain_releases() {
	previous="$1"
	supports_retain "$BIN_PATH" || return 0
	mkdir -p "$RELEASES_DIR" 2>/dev/null || return 0
	marker="${RELEASES_DIR}/.current"
	if [ -n "$previous" ] && [ -f "$marker" ]; then
		old="$(cat "$marker")"
		"$BIN_PATH" retain --version "$old" --file "$previous" --releases-dir "$RELEASES_DIR" >/dev/null 2>&1 ||
			warn "could not keep the previous binary (${old}) for rollback"
	fi
	case "$VERSION" in
	v[0-9]*)
		if "$BIN_PATH" retain --version "$VERSION" --file "$BIN_PATH" --releases-dir "$RELEASES_DIR" >/dev/null 2>&1; then
			printf '%s\n' "$VERSION" >"$marker"
		else
			warn "could not keep ${VERSION} for rollback"
		fi
		;;
	esac
}

# supports_version greps for the usage text instead of running the binary: an
# older release would ignore an unknown argument and start serving.
supports_version() {
	[ -f "$1" ] && grep -aq 'usage: levelrail version \[--json\]' "$1"
}

# binary_schema prints the schema version binary $1 supports, or nothing when
# it cannot say. A running install's database is migrated to its own binary's
# schema at every start, so for the installed binary this is the database's.
binary_schema() {
	supports_version "$1" || return 0
	"$1" version --json 2>/dev/null | sed -n 's/.*"schema_version": *\([0-9][0-9]*\).*/\1/p' | head -n 1
}

# check_schema_compat refuses, before anything is stopped or replaced, a
# release whose schema is older than the installed database's.
check_schema_compat() {
	[ -x "$BIN_PATH" ] || return 0
	have="$(binary_schema "$BIN_PATH")"
	want="$(binary_schema "$1")"
	[ -n "$have" ] && [ -n "$want" ] || return 0
	[ "$want" -ge "$have" ] && return 0
	rm -f "${BIN_PATH}.pre-upgrade"
	fatal "cannot move to ${VERSION}: your database is at schema ${have} and ${VERSION} supports schema ${want}, so it would refuse to start. Nothing was changed. Safe next step: stay on the installed release, or restore a backup taken on the older schema with 'sudo ${BIN_PATH} rollback --to ${VERSION} --restore-backup NAME' (see 'sudo ${BIN_PATH} rollback --help')."
}

# engine_note records why the engine is missing or stale; the server reports it
# in GET /api/v1/system/core.
engine_note() {
	printf '%s\n' "$1" >"${INSTALL_DIR}/levelrail-core.error" 2>/dev/null || true
	warn "$1"
}

# engine_download puts a verified engine $1 into directory $2 from the package
# registry: plain curl, checked against the registry's sha512 integrity.
engine_download() {
	arch="$GOARCH"
	[ "$GOARCH" = "amd64" ] && arch="x64"
	reg="${LEVELRAIL_ENGINE_REGISTRY:-https://registry.npmjs.org}"
	meta="$(curl -fsSL --proto '=https' --tlsv1.2 --connect-timeout 10 --max-time 60 \
		"${reg%/}/@levelrail/core-linux-${arch}/$1" 2>/dev/null)" || return 1
	want="$(printf '%s' "$meta" | sed -n 's/.*"integrity": *"sha512-\([A-Za-z0-9+\/=]*\)".*/\1/p' | head -n 1)"
	url="$(printf '%s' "$meta" | sed -n 's/.*"tarball": *"\([^"]*\)".*/\1/p' | head -n 1)"
	case "$url" in https://*) ;; *) return 1 ;; esac
	[ -n "$want" ] || return 1
	curl -fsSL --proto '=https' --tlsv1.2 --connect-timeout 10 --max-time 600 -o "$2/engine.tgz" "$url" 2>/dev/null || return 1
	got="$(openssl dgst -sha512 -binary "$2/engine.tgz" | openssl base64 -A)"
	[ "$got" = "$want" ] || return 1
	tar -xzf "$2/engine.tgz" -C "$2" package/bin/levelrail-core package/bin/levelrail-core.sig 2>/dev/null || return 1
	[ -s "$2/package/bin/levelrail-core" ] && [ -s "$2/package/bin/levelrail-core.sig" ]
}

# install_engine fetches the optional decision engine pinned for this release,
# best effort: any failure keeps what was there and the install continues.
install_engine() {
	[ "$OFFLINE" -eq 0 ] || return 0
	ev="${LEVELRAIL_ENGINE_VERSION:-}"
	if [ -z "$ev" ]; then
		ev="$(curl -fsSL --proto '=https' --tlsv1.2 --connect-timeout 10 --max-time 20 \
			"https://raw.githubusercontent.com/${REPO}/${VERSION}/release/engine-version.txt" 2>/dev/null | tr -d '[:space:]')" || ev=""
	fi
	case "$ev" in
	[0-9]*.[0-9]*.[0-9]*) ;;
	*) return 0 ;;
	esac
	if ! command -v openssl >/dev/null 2>&1; then
		engine_note "Optional decision engine ${ev} skipped (openssl not found). The built-in engine is used."
		return 0
	fi
	eng_tmp="$(mktemp -d)"
	if engine_download "$ev" "$eng_tmp" && swap_engine "$eng_tmp/package/bin"; then
		printf '%s %s\n' "$VERSION" "$ev" >"${INSTALL_DIR}/levelrail-core.version"
		rm -f "${INSTALL_DIR:?}/levelrail-core.error"
		log "Optional decision engine ${ev} installed."
	else
		engine_note "Optional decision engine ${ev} could not be fetched. Continuing without the update."
	fi
	rm -rf "${eng_tmp:?}"
}

# swap_engine keeps the current engine as .prev and renames the one in $1 over it.
swap_engine() {
	for f in levelrail-core levelrail-core.sig levelrail-core.version; do
		rm -f "${INSTALL_DIR:?}/${f:?}.prev"
		[ ! -f "${INSTALL_DIR}/${f}" ] || cp -p "${INSTALL_DIR}/${f}" "${INSTALL_DIR}/${f}.prev" || return 1
	done
	install -m 0755 "$1/levelrail-core" "${INSTALL_DIR}/levelrail-core.new" &&
		install -m 0644 "$1/levelrail-core.sig" "${INSTALL_DIR}/levelrail-core.sig.new" &&
		mv -f "${INSTALL_DIR}/levelrail-core.new" "${INSTALL_DIR}/levelrail-core" &&
		mv -f "${INSTALL_DIR}/levelrail-core.sig.new" "${INSTALL_DIR}/levelrail-core.sig" || return 1
	ENGINE_SWAPPED=1
}

drop_engine_backups() {
	for f in levelrail-core levelrail-core.sig levelrail-core.version; do
		rm -f "${INSTALL_DIR:?}/${f:?}.prev"
	done
}

# restore_engine undoes swap_engine from the same run.
restore_engine() {
	[ "${ENGINE_SWAPPED:-0}" -eq 1 ] || return 0
	for f in levelrail-core levelrail-core.sig levelrail-core.version; do
		if [ -f "${INSTALL_DIR}/${f}.prev" ]; then
			mv -f "${INSTALL_DIR}/${f}.prev" "${INSTALL_DIR}/${f}"
		else
			rm -f "${INSTALL_DIR:?}/${f:?}"
		fi
	done
}

install_binary() {
	tmp_dir="$(mktemp -d)"
	trap 'rm -rf "$tmp_dir" "${BUNDLE_DIR:-}"' EXIT
	fetch_binary "$tmp_dir/$BINARY_NAME"
	[ "$SAME_BINARY" -eq 1 ] || check_schema_compat "$tmp_dir/$BINARY_NAME"
	mkdir -p "$INSTALL_DIR"
	previous=""
	if [ -x "$BIN_PATH" ]; then
		cp -p "$BIN_PATH" "$tmp_dir/previous"
		previous="$tmp_dir/previous"
	fi
	install -m 0755 "$tmp_dir/$BINARY_NAME" "$BIN_PATH"
	install_engine
	ensure_link_user
	retain_releases "$previous"
}

# The network-facing link process runs as this account, never as root. Without it
# the server keeps linking off, so a failure here only warns.
LINK_USER="levelrail-link"
LINK_USER_NOTE="Levelrail server links"
ensure_link_user() {
	! id "$LINK_USER" >/dev/null 2>&1 || return 0
	nologin="$(command -v nologin 2>/dev/null)" || nologin=/bin/false
	if command -v useradd >/dev/null 2>&1; then
		useradd --system --user-group --no-create-home --home-dir /nonexistent --shell "$nologin" --comment "$LINK_USER_NOTE" "$LINK_USER" >/dev/null 2>&1 && return 0
	elif command -v addgroup >/dev/null 2>&1 && command -v adduser >/dev/null 2>&1; then
		addgroup -S "$LINK_USER" >/dev/null 2>&1 || true
		adduser -S -D -H -h /nonexistent -s "$nologin" -g "$LINK_USER_NOTE" -G "$LINK_USER" "$LINK_USER" >/dev/null 2>&1 && return 0
	fi
	warn "could not create the system user ${LINK_USER}, so linking to other servers stays unavailable"
}

# remove_link_user only deletes the account this installer made.
remove_link_user() {
	grep -q "^${LINK_USER}:.*:${LINK_USER_NOTE}:" /etc/passwd 2>/dev/null || return 0
	if command -v userdel >/dev/null 2>&1; then
		userdel "$LINK_USER" >/dev/null 2>&1 || return 0
	else
		deluser "$LINK_USER" >/dev/null 2>&1 || return 0
	fi
	log "Removed the system user ${LINK_USER}."
}

write_brand() {
	mkdir -p "$DATA_DIR"
	chmod 0750 "$DATA_DIR"
	[ ! -f "$DATA_DIR/brand.yaml" ] || return 0
	cat >"$DATA_DIR/brand.yaml" <<-EOF
		name: Levelrail
		short_name: Levelrail
		binary_name: levelrail
		domain: levelrail.com
		support_url: https://github.com/glincker/levelrail/issues
		docs_url: https://docs.levelrail.com
		primary_color: ""
		logo_svg: ""
	EOF
}

write_socket_units() {
	cat >"/etc/systemd/system/${HTTP_SOCKET_UNIT}" <<EOF
[Unit]
Description=Levelrail ingress HTTP socket (held open across control plane restarts)

[Socket]
ListenStream=${HTTP_PORT}
FileDescriptorName=http
Service=${SERVICE_NAME}.service

[Install]
WantedBy=sockets.target
EOF
	cat >"/etc/systemd/system/${HTTPS_SOCKET_UNIT}" <<EOF
[Unit]
Description=Levelrail ingress HTTPS socket (held open across control plane restarts)

[Socket]
ListenStream=${HTTPS_PORT}
FileDescriptorName=https
Service=${SERVICE_NAME}.service

[Install]
WantedBy=sockets.target
EOF
}

# remove_socket_units goes back to the control plane binding 80/443 itself.
remove_socket_units() {
	systemctl disable --now "$HTTP_SOCKET_UNIT" "$HTTPS_SOCKET_UNIT" >/dev/null 2>&1 || true
	rm -f "/etc/systemd/system/${HTTP_SOCKET_UNIT}" "/etc/systemd/system/${HTTPS_SOCKET_UNIT}"
}

# socket_ports_stale is true when existing socket units listen on other ports
# than this run chose. systemd keeps the old socket open until it is stopped.
socket_ports_stale() {
	[ -f "/etc/systemd/system/${HTTP_SOCKET_UNIT}" ] || return 1
	! grep -qx "ListenStream=${HTTP_PORT}" "/etc/systemd/system/${HTTP_SOCKET_UNIT}" ||
		! grep -qx "ListenStream=${HTTPS_PORT}" "/etc/systemd/system/${HTTPS_SOCKET_UNIT}" 2>/dev/null
}

stop_sockets() {
	systemctl stop "$SERVICE_NAME" >/dev/null 2>&1 || true
	systemctl stop "$HTTP_SOCKET_UNIT" "$HTTPS_SOCKET_UNIT" >/dev/null 2>&1 || true
}

# render_unit prints the main unit. Addresses live in the drop-in, so an
# upgrade that rewrites this file can never reset them.
render_unit() {
	socket_deps=""
	if [ "$SOCKET_ACTIVATION" = "1" ] || [ -f "/etc/systemd/system/${HTTP_SOCKET_UNIT}" ]; then
		socket_deps="Requires=${HTTP_SOCKET_UNIT} ${HTTPS_SOCKET_UNIT}
After=${HTTP_SOCKET_UNIT} ${HTTPS_SOCKET_UNIT}"
	fi
	runtime_unit="docker.service"
	[ "$RUNTIME" != "podman" ] || runtime_unit="podman.socket"
	cat <<EOF
[Unit]
Description=Levelrail control plane
After=network-online.target ${runtime_unit}
Requires=${runtime_unit}
Wants=network-online.target
${socket_deps}

[Service]
ExecStart=${BIN_PATH}
WorkingDirectory=${DATA_DIR}
Environment=APP_DATA_DIR=${DATA_DIR}
Restart=on-failure
RestartSec=5
NoNewPrivileges=yes
PrivateTmp=yes
ProtectHome=yes
ProtectKernelModules=yes
ProtectControlGroups=yes
RestrictSUIDSGID=yes
LockPersonality=yes

[Install]
WantedBy=multi-user.target
EOF
}

write_unit() {
	render_unit >"$UNIT_PATH"
}

# write_restart_policy stops systemd from restart-looping a binary that
# refused to start because the database is newer than it (exit status 78).
RESTART_POLICY_PATH="${DROPIN_DIR}/20-restart-policy.conf"
write_restart_policy() {
	mkdir -p "$DROPIN_DIR"
	printf '%s\n' "# Written by install.sh. A binary older than the database exits 78 and must not be restarted." \
		"[Service]" "RestartPreventExitStatus=78 79" >"$RESTART_POLICY_PATH"
}

# write_protection keeps the kernel OOM killer away from the control plane and
# bounds restarts. It is a drop-in so the main unit and other drop-ins stay
# untouched; a later 40-*.conf overrides any value. LEVELRAIL_PROTECT=0 skips it.
PROTECT_CHANGED=0
PROTECT_PATH="${DROPIN_DIR}/30-protection.conf"
PROTECT_MARK="# Written by install.sh (levelrail host protection)."
render_protection() {
	oom="${LEVELRAIL_OOM_SCORE_ADJUST:--900}"
	rsec="${LEVELRAIL_RESTART_SEC:-5}"
	burst="${LEVELRAIL_START_LIMIT_BURST:-20}"
	window="${LEVELRAIL_START_LIMIT_INTERVAL_SEC:-600}"
	mlow="${LEVELRAIL_MEMORY_LOW:-256M}"
	case "$oom$rsec$burst$window" in
	*[!0-9-]*) fatal "LEVELRAIL_OOM_SCORE_ADJUST, LEVELRAIL_RESTART_SEC, LEVELRAIL_START_LIMIT_BURST and LEVELRAIL_START_LIMIT_INTERVAL_SEC must be integers" ;;
	esac
	case "$mlow" in
	*[!0-9KMGkmg]*) fatal "LEVELRAIL_MEMORY_LOW must look like 256M" ;;
	esac
	cat <<EOF
${PROTECT_MARK}
# Why: on a busy host the kernel OOM killer picks the biggest victims, and a
# killed control plane leaves every app unmanaged. A negative OOMScoreAdjust makes
# other processes die first. Restart=always with a start limit restarts a killed
# process after RestartSec but stops a crash loop instead of spinning forever.
# Override: add ${DROPIN_DIR}/40-local.conf (it sorts later), then
# systemctl daemon-reload && systemctl restart ${SERVICE_NAME}.
[Unit]
StartLimitIntervalSec=${window}
StartLimitBurst=${burst}

[Service]
OOMScoreAdjust=${oom}
Restart=always
RestartSec=${rsec}
TasksMax=infinity
MemoryLow=${mlow}
EOF
}

# apply_protection reports what it did on one line and returns 0 when the file
# is already current, so reruns on every upgrade are no-ops.
apply_protection() {
	[ "${LEVELRAIL_PROTECT:-1}" != "0" ] || {
		log "Host protection drop-in skipped (LEVELRAIL_PROTECT=0)."
		return 0
	}
	if [ "$DRY_RUN" -eq 1 ]; then
		log "Dry run: would write ${PROTECT_PATH}:"
		render_protection
		return 0
	fi
	if ! command -v systemctl >/dev/null 2>&1 || [ ! -d /run/systemd/system ]; then
		warn "systemd not detected, skipping the host protection drop-in"
		return 0
	fi
	if [ -f "$PROTECT_PATH" ] && ! grep -qF "$PROTECT_MARK" "$PROTECT_PATH"; then
		log "Kept ${PROTECT_PATH}: it was edited by hand."
		return 0
	fi
	protect_tmp="$(mktemp)"
	render_protection >"$protect_tmp"
	if [ -f "$PROTECT_PATH" ] && cmp -s "$protect_tmp" "$PROTECT_PATH"; then
		rm -f "$protect_tmp"
		log "Host protection drop-in already current."
		return 0
	fi
	mkdir -p "$DROPIN_DIR"
	cat "$protect_tmp" >"$PROTECT_PATH"
	rm -f "$protect_tmp"
	PROTECT_CHANGED=1
	log "Wrote ${PROTECT_PATH} (applies on the next restart of ${SERVICE_NAME})."
}

do_protect() {
	[ "$DRY_RUN" -eq 1 ] || [ -f "$UNIT_PATH" ] || fatal "${UNIT_PATH} not found, install Levelrail first."
	apply_protection
	if [ "$PROTECT_CHANGED" -eq 1 ]; then
		systemctl daemon-reload
		log "Restart when convenient to apply it: systemctl restart ${SERVICE_NAME}"
	fi
}

# write_dropin stores every installer-chosen address, so upgrades keep them.
write_dropin() {
	mkdir -p "$DROPIN_DIR"
	{
		printf '%s\n' "# Written by install.sh. Upgrades read this back and never reset it." \
			"# After editing: systemctl daemon-reload && systemctl restart ${SERVICE_NAME}" \
			"[Service]" \
			"Environment=APP_HTTP_ADDR=${DASHBOARD_BIND}:${DASHBOARD_PORT}" \
			"Environment=APP_INGRESS_HTTP_ADDR=:${HTTP_PORT}" \
			"Environment=APP_INGRESS_HTTPS_ADDR=:${HTTPS_PORT}"
		[ -z "$PUBLIC_HOST" ] || printf 'Environment=APP_PUBLIC_HOST=%s\n' "$PUBLIC_HOST"
		[ -z "$SERVER_PROFILE" ] || printf 'Environment=APP_SERVER_PROFILE=%s\n' "$SERVER_PROFILE"
		[ -z "$REGISTRY_MIRROR" ] || printf 'Environment=APP_REGISTRY_MIRROR_PREFIX=%s\n' "$REGISTRY_MIRROR"
		[ "$RUNTIME" != "podman" ] || printf 'Environment=APP_CONTAINER_RUNTIME_SOCKET=%s\n' "$PODMAN_SOCKET"
		# An offline host must not wait on the remote database catalog or poll for updates.
		[ "$OFFLINE" -eq 0 ] || printf 'Environment=APP_DB_CATALOG_REMOTE=off\nEnvironment=APP_ANNOUNCEMENTS=off\nEnvironment=APP_PUBLIC_IP_DETECT=off\nEnvironment=APP_UPDATE_CHECK_INTERVAL=%s\n' "${LEVELRAIL_OFFLINE_UPDATE_CHECK_INTERVAL:-8760h}"
	} >"$DROPIN_PATH"
}

# settings_requested is true when this run passed a setting the drop-in holds.
settings_requested() {
	[ "$HTTP_PORT_PINNED" -eq 1 ] || [ "$HTTPS_PORT_PINNED" -eq 1 ] || [ "$DASHBOARD_PORT_PINNED" -eq 1 ] ||
		[ "$PUBLIC_HOST_PINNED" -eq 1 ] || [ "$PROFILE_PINNED" -eq 1 ] || [ "$RUNTIME_PINNED" -eq 1 ] ||
		[ "$REGISTRY_MIRROR_PINNED" -eq 1 ] || [ "$OFFLINE" -eq 1 ]
}

# ensure_dropin keeps an existing drop-in untouched unless settings were
# passed this run, and builds it from the legacy main unit's values otherwise.
ensure_dropin() {
	if [ -f "$DROPIN_PATH" ] && ! settings_requested && [ "$COEXIST" -eq 0 ] && [ "$SETTINGS_CHANGED" -eq 0 ]; then
		return 0
	fi
	write_dropin
}

# warn_unit_drift flags a main unit that differs from what this installer
# would write, ignoring the address lines that moved to the drop-in.
UNIT_DRIFTED=0
strip_addr_lines() {
	grep -v -e '^Environment=APP_HTTP_ADDR=' -e '^Environment=APP_INGRESS_HTTP_ADDR=' -e '^Environment=APP_INGRESS_HTTPS_ADDR=' || true
}
warn_unit_drift() {
	[ -f "$UNIT_PATH" ] || return 0
	drift_dir="$(mktemp -d)"
	render_unit | strip_addr_lines >"$drift_dir/want"
	strip_addr_lines <"$UNIT_PATH" >"$drift_dir/have"
	if ! cmp -s "$drift_dir/want" "$drift_dir/have"; then
		UNIT_DRIFTED=1
		warn "${UNIT_PATH} differs from what this installer writes (hand edits or an older installer). Keep overrides in ${DROPIN_DIR}/."
	fi
	rm -rf "$drift_dir"
}

# warn_taken_ports tells an upgrading operator when the configured ingress
# ports are held by something else while the service is down.
warn_taken_ports() {
	service_active && return 0
	for port in "$HTTP_PORT" "$HTTPS_PORT"; do
		if port_listening "$port"; then
			warn "port ${port} is held by $(port_holders "$port"); the control plane cannot bind it. Run: install.sh upgrade --coexist (see ${PROXY_DOCS_URL})"
		fi
	done
}

# configure_ufw allows SSH before anything else and only enables ufw if it
# was not already active, so it can never lock the operator out.
configure_ufw() {
	[ "${LEVELRAIL_CONFIGURE_UFW:-0}" = "1" ] || return 0
	if [ "$COEXIST_ACTIVE" -eq 1 ]; then
		log "Coexist mode: leaving ufw alone, your existing proxy owns the public ports."
		return 0
	fi
	if ! command -v ufw >/dev/null 2>&1; then
		log "LEVELRAIL_CONFIGURE_UFW=1 set, but ufw is not installed, skipping."
		return 0
	fi
	log "Configuring ufw (LEVELRAIL_CONFIGURE_UFW=1)..."
	was_active=0
	ufw status 2>/dev/null | grep -q "^Status: active" && was_active=1
	ufw allow OpenSSH >/dev/null 2>&1 || ufw allow 22/tcp >/dev/null 2>&1
	ufw allow "${HTTP_PORT}/tcp" >/dev/null 2>&1
	ufw allow "${HTTPS_PORT}/tcp" >/dev/null 2>&1
	ufw allow "${HTTPS_PORT}/udp" >/dev/null 2>&1
	if [ "$was_active" -eq 1 ]; then
		log "ufw was already active, added rules without re-enabling."
	else
		ufw --force enable >/dev/null 2>&1
		log "ufw enabled: SSH, ${HTTP_PORT}/tcp, ${HTTPS_PORT}/tcp, and ${HTTPS_PORT}/udp (HTTP/3) are allowed, everything else denied by default."
	fi
}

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

# agent_port prints the agent listener port, or nothing when it is loopback only.
agent_port() {
	addr="${APP_AGENT_ADDR:-}"
	if [ -z "$addr" ]; then
		for f in "$UNIT_PATH" "$DROPIN_DIR"/*.conf; do
			v="$(unit_env "$f" APP_AGENT_ADDR)"
			[ -z "$v" ] || addr="$v"
		done
	fi
	case "$addr" in 127.* | localhost:* | "[::1]:"*) return 0 ;; esac
	port="${addr##*:}"
	valid_port "$port" || port=9443
	printf '%s' "$port"
}

# node_port_specs: 51820 is the fixed WireGuard mesh port (network.DefaultListenPort).
node_port_specs() {
	port="$(agent_port)"
	[ -z "$port" ] || printf '%s/tcp ' "$port"
	printf '51820/udp'
}

open_node_ports() {
	# shellcheck disable=SC2046
	open_ports "$FIREWALL_RECORD" $(node_port_specs)
}

# print_service_log shows the last service log lines on a failed start. Output
# gets pasted into issues, so lines that may carry a credential are dropped.
print_service_log() {
	command -v journalctl >/dev/null 2>&1 || return 0
	case "$LOG_LINES" in "" | *[!0-9]*) LOG_LINES=40 ;; esac
	recent="$(journalctl -u "$SERVICE_NAME" -n "$LOG_LINES" --no-pager 2>/dev/null |
		sed '/BEGIN [A-Z ]*PRIVATE KEY/,/END [A-Z ]*PRIVATE KEY/d' |
		grep -viE 'token|secret|passw|authorization|bearer|cookie|credential|api[_-]?key|master[_. -]?key|private key|setup=|pairing|://[^/ ]*@' || true)"
	[ -n "$recent" ] || return 0
	printf 'Last service log lines (lines that may hold credentials are left out):\n%s\n' "$recent" >&2
}

wait_healthy() {
	log "Waiting for the control plane to come up..."
	waited=0
	while [ "$waited" -lt "$HEALTH_WAIT" ]; do
		if curl -fsS --max-time 3 -o /dev/null "http://127.0.0.1:${DASHBOARD_PORT}/healthz" 2>/dev/null; then
			log "Control plane is healthy."
			return 0
		fi
		sleep 2
		waited=$((waited + 2))
	done
	print_service_log
	fatal "control plane did not become healthy within ${HEALTH_WAIT}s. Check: systemctl status ${SERVICE_NAME} && journalctl -u ${SERVICE_NAME} -n 100 --no-pager"
}

# healthy_within polls /healthz for up to $HEALTH_WAIT seconds and reports the
# result without exiting, so an upgrade can roll back instead of dying.
healthy_within() {
	waited=0
	while [ "$waited" -lt "$HEALTH_WAIT" ]; do
		if curl -fsS --max-time 3 -o /dev/null "http://127.0.0.1:${DASHBOARD_PORT}/healthz" 2>/dev/null; then
			return 0
		fi
		sleep 2
		waited=$((waited + 2))
	done
	return 1
}

# rollback_failed_upgrade puts the binary saved before the upgrade back and
# restarts. It cannot undo a schema migration: if the previous binary refuses
# the migrated database, the printed recovery commands do that.
rollback_failed_upgrade() {
	previous="$1"
	warn "${VERSION} did not become healthy within ${HEALTH_WAIT}s, restoring the previous binary"
	# Read before the restart, so the tail shows the failed release.
	print_service_log
	systemctl stop "$SERVICE_NAME" >/dev/null 2>&1 || true
	rm -f "${DATA_DIR}/upgrade-context.json"
	install -m 0755 "$previous" "$BIN_PATH"
	restore_engine
	systemctl start "$SERVICE_NAME" >/dev/null 2>&1 || true
	if healthy_within; then
		rm -f "$previous"
		fatal "upgrade to ${VERSION} rolled back: the previous release is running again and your data was not touched by the installer. Check: journalctl -u ${SERVICE_NAME} -n 100 --no-pager"
	fi
	fatal "upgrade to ${VERSION} failed and the previous binary is not healthy either. It is kept at ${previous}. The database may have been migrated: list restore points with 'sudo ${BIN_PATH} restore-snapshot --list'. For an upgrade that also restores data automatically use: levelrail-cli upgrade --apply"
}

discover_public_ip() {
	[ "$OFFLINE" -eq 0 ] || return 0
	PUBLIC_IP="${LEVELRAIL_PUBLIC_IP:-}"
	[ -z "$PUBLIC_IP" ] || return 0
	case "$PUBLIC_HOST" in
	*[!0-9.]* | "") ;;
	*)
		PUBLIC_IP="$PUBLIC_HOST"
		return 0
		;;
	esac
	for svc in https://api.ipify.org https://ifconfig.me/ip; do
		PUBLIC_IP="$(curl -4 -fsS --proto "$HTTPS_ONLY" --connect-timeout 3 --max-time 5 "$svc" 2>/dev/null | tr -d '[:space:]' || true)"
		case "$PUBLIC_IP" in
		*[!0-9.]* | "") PUBLIC_IP="" ;;
		*) return 0 ;;
		esac
	done
}

# start_temp_listener serves port $1 for at most 20s so the reachability
# probe has something to connect to when nothing else listens there yet.
TEMP_PID=""
TEMP_DIR=""
start_temp_listener() {
	TEMP_PID=""
	command -v python3 >/dev/null 2>&1 || return 1
	command -v timeout >/dev/null 2>&1 || return 1
	if ! python3 -c 'import sys; sys.exit(0 if sys.version_info >= (3, 7) else 1)' 2>/dev/null; then
		log "  python3 is older than 3.7, so no temporary listener is started"
		return 1
	fi
	# An empty directory keeps the probe listener from exposing the working directory.
	TEMP_DIR="$(mktemp -d)" || return 1
	mkdir -p "$TEMP_DIR/empty"
	trap 'stop_temp_listener; rm -rf "${tmp_dir:-}" "${BUNDLE_DIR:-}"' EXIT
	timeout 20 python3 -m http.server "$1" --bind 0.0.0.0 --directory "$TEMP_DIR/empty" >/dev/null 2>&1 &
	TEMP_PID=$!
	tries=0
	while [ "$tries" -lt 10 ]; do
		port_listening "$1" && return 0
		sleep 0.3 2>/dev/null || sleep 1
		tries=$((tries + 1))
	done
	stop_temp_listener
	return 1
}

stop_temp_listener() {
	if [ -n "$TEMP_PID" ]; then
		kill "$TEMP_PID" 2>/dev/null || true
		wait "$TEMP_PID" 2>/dev/null || true
		TEMP_PID=""
	fi
	if [ -n "$TEMP_DIR" ]; then
		rm -rf "$TEMP_DIR"
		TEMP_DIR=""
	fi
}

# reachability_test probes 80/443 on the public IP, the way a visitor or an
# ACME server would. Curl exit 7 (refused) or 28 (timeout) means blocked;
# anything else, TLS errors included, proves the TCP port is reachable.
reachability_test() {
	[ "$OFFLINE" -eq 0 ] || return 0
	[ "${LEVELRAIL_SKIP_REACHABILITY:-0}" != "1" ] || return 0
	if [ "$HTTP_PORT" != "80" ] || [ "$HTTPS_PORT" != "443" ]; then
		log "Ingress is on ${HTTP_PORT}/${HTTPS_PORT}, not 80/443, so automatic ACME TLS is already off; skipping the reachability test."
		return 0
	fi
	if [ -z "$PUBLIC_IP" ]; then
		warn "could not determine this server's public IP, skipping the port 80/443 reachability test"
		return 0
	fi
	log "Checking that ports 80 and 443 are reachable at ${PUBLIC_IP}..."
	blocked=""
	for port in "$HTTP_PORT" "$HTTPS_PORT"; do
		scheme="http"
		[ "$port" != "443" ] || scheme="https"
		if ! port_listening "$port" && ! start_temp_listener "$port"; then
			log "  port $port: skipped (nothing listening and no python3 for a temporary listener)"
			continue
		fi
		rc=0
		curl -k -s -o /dev/null --connect-timeout 4 --max-time 8 "${scheme}://${PUBLIC_IP}:${port}/" || rc=$?
		stop_temp_listener
		case "$rc" in
		7 | 28)
			log "  port $port: NOT reachable"
			blocked="$blocked $port"
			;;
		*) log "  port $port: reachable" ;;
		esac
	done
	if [ -z "$blocked" ]; then
		REACH_STATE="ok"
		return 0
	fi
	REACH_STATE="blocked"
	BLOCKED_PORTS="${blocked# }"
	warn "port(s)${blocked} did not answer on ${PUBLIC_IP}. Apps and TLS certificates need 80 and 443 open."
	cat <<EOF
  If this server runs a host firewall, open the ports:
    ufw:        sudo ufw allow 80/tcp && sudo ufw allow 443/tcp
    firewalld:  sudo firewall-cmd --permanent --add-service=http --add-service=https && sudo firewall-cmd --reload
  Also check your cloud provider's firewall or security group.
  Some providers never route a server's own public IP back to itself, so
  this check can fail even when the ports are open to the internet.
EOF
}

# print_cloud_rules shows the provider firewall rules to open. The CLI knows
# the provider; without it only the generic ports line can be given.
print_cloud_rules() {
	[ "$REACH_STATE" = "blocked" ] || { [ -n "$DOMAIN_HINT" ] && [ -n "$EMAIL_HINT" ]; } || return 0
	[ "$HTTP_PORT" = "80" ] && [ "$HTTPS_PORT" = "443" ] || return 0
	if command -v levelrail-cli >/dev/null 2>&1 && levelrail-cli doctor cloud 2>/dev/null; then
		return 0
	fi
	log "Cloud firewall: allow inbound TCP 80 and 443 (keep 22 for SSH) in your provider's firewall or security group."
}

# enable_https_after_healthy turns HTTPS on for --domain only when every
# check passes. A failed check prints why and the command to run by hand; it
# never retries and never fails the install.
enable_https_after_healthy() {
	[ "$OFFLINE" -eq 0 ] || return 0
	[ -n "$DOMAIN_HINT" ] && [ -n "$EMAIL_HINT" ] || return 0
	base="sudo APP_DATA_DIR=${DATA_DIR} ${BIN_PATH} enable-https --domain ${DOMAIN_HINT} --email ${EMAIL_HINT}"
	problems=""
	resolved="$(getent ahostsv4 "$DOMAIN_HINT" 2>/dev/null | awk '{ print $1 }' | sort -u | tr '\n' ' ' | sed 's/ $//')"
	if [ -z "$PUBLIC_IP" ]; then
		problems="${problems}  - this server's public IP could not be determined, so DNS was not compared\n"
	elif [ -z "$resolved" ]; then
		problems="${problems}  - ${DOMAIN_HINT} does not resolve: create an A record pointing at ${PUBLIC_IP}\n"
	else
		case " $resolved " in
		*" $PUBLIC_IP "*) ;;
		*) problems="${problems}  - ${DOMAIN_HINT} resolves to ${resolved}, not ${PUBLIC_IP}: fix the A record\n" ;;
		esac
	fi
	case "$REACH_STATE" in
	ok) ;;
	blocked) problems="${problems}  - port 80 or 443 did not answer from outside: open both in the provider firewall (rules above)\n" ;;
	*) problems="${problems}  - ports 80 and 443 were not verified from outside (check skipped)\n" ;;
	esac
	if [ -n "$problems" ]; then
		log "HTTPS for ${DOMAIN_HINT} was not enabled:"
		printf '%b' "$problems"
		log "Once fixed, enable it with a staging certificate first:"
		log "  ${base} --staging"
		return 0
	fi
	log "DNS and ports 80/443 check out. Enabling HTTPS for ${DOMAIN_HINT} with a staging certificate first..."
	rc=0
	APP_DATA_DIR="$DATA_DIR" "$BIN_PATH" enable-https --domain "$DOMAIN_HINT" --email "$EMAIL_HINT" --staging || rc=$?
	if [ "$rc" -ne 0 ]; then
		log "HTTPS for ${DOMAIN_HINT} was not enabled (exit ${rc}). Retry with:"
		log "  ${base} --staging"
		return 0
	fi
	log "When the staging certificate shows issued (levelrail-cli settings ingress https status), switch to the trusted one:"
	log "  ${base}"
}

# local_ips lists this host's global addresses, skipping container bridges
# and virtual interfaces, which are unreachable from anywhere useful.
local_ips() {
	if command -v ip >/dev/null 2>&1; then
		ip -o addr show scope global 2>/dev/null | while read -r _ ifname fam addr _; do
			case "$ifname" in docker* | br-* | veth* | cni* | flannel* | virbr* | lo) continue ;; esac
			case "$fam" in inet) printf '%s\n' "${addr%%/*}" ;; esac
		done
		return 0
	fi
	for ip in $(hostname -I 2>/dev/null || true); do
		case "$ip" in *:* | 172.1[6-9].* | 172.2[0-9].* | 172.3[01].*) continue ;; esac
		printf '%s\n' "$ip"
	done
}

# behind_nat sets LAN_IP when every local IPv4 is private and none is the public
# one. A reachable probe means ports are already forwarded, so nothing is said.
behind_nat() {
	LAN_IP=""
	case "$PUBLIC_IP" in "" | *[!0-9.]*) return 1 ;; esac
	[ "$REACH_STATE" != "ok" ] || return 1
	addrs="$(local_ips)"
	for ip in $addrs; do
		[ "$ip" != "$PUBLIC_IP" ] || return 1
		case "$ip" in
		10.* | 192.168.* | 172.1[6-9].* | 172.2[0-9].* | 172.3[01].* | 100.6[4-9].* | 100.[7-9][0-9].* | 100.1[01][0-9].* | 100.12[0-7].*) ;;
		*) return 1 ;;
		esac
		[ -n "$LAN_IP" ] || LAN_IP="$ip"
	done
	[ -n "$LAN_IP" ] || return 1
	# With several private addresses, the default route's source is the LAN one.
	src="$(ip -4 route get "$PUBLIC_IP" 2>/dev/null | sed -n 's/.* src \([0-9.]*\).*/\1/p' || true)"
	if [ -n "$src" ] && printf '%s\n' "$addrs" | grep -qxF "$src"; then LAN_IP="$src"; fi
}

print_nat_hint() {
	behind_nat || return 0
	log "This server is behind NAT: its public address ${PUBLIC_IP} is not on any of its interfaces."
	log "Links using ${PUBLIC_IP} will not work from outside until one of these is done:"
	log "  - forward ports 80 and 443 on your router to ${LAN_IP} (ports ${HTTP_PORT} and ${HTTPS_PORT}), or"
	log "  - use a tunnel, which needs no open port: ${TUNNEL_DOCS_URL}"
	log "On a cloud VM with a mapped public IP, only the provider firewall needs the ports."
	log "From your own network, use the private network address below."
	log ""
}

dashboard_link() {
	case "$1" in *:*) host="[$1]" ;; *) host="$1" ;; esac
	if [ -n "$token" ]; then
		printf '%s://%s:%s/login#setup=%s' "$DASHBOARD_SCHEME" "$host" "$DASHBOARD_PORT" "$token"
	else
		printf '%s://%s:%s' "$DASHBOARD_SCHEME" "$host" "$DASHBOARD_PORT"
	fi
}

# print_coexist_summary replaces the public-IP links: the dashboard is bound
# to loopback, so the way in is an SSH tunnel until the proxy fronts it.
print_coexist_summary() {
	domain="${DOMAIN_HINT:-<your-domain>}"
	login="http://127.0.0.1:${DASHBOARD_PORT}"
	[ -z "$token" ] || login="${login}/login#setup=${token}"
	host="${PUBLIC_IP:-<server-ip>}"
	log ""
	headline "Levelrail ${VERSION} installed and running next to your existing proxy."
	cat <<EOF

  Ingress:    http :${HTTP_PORT}, https :${HTTPS_PORT} (point your proxy at these)
  Dashboard:  127.0.0.1:${DASHBOARD_PORT} only, not exposed on the network

HTTPS was not issued here: your proxy owns ports 80 and 443, so terminate TLS there.
Open the dashboard through an SSH tunnel from your own machine:
  ssh -L ${DASHBOARD_PORT}:127.0.0.1:${DASHBOARD_PORT} root@${host}
  then browse to ${login}

Next, wire your domain through the existing proxy and check it end to end:
  levelrail-cli proxy --domain ${domain} --verify
(CLI install: $(cli_get_hint). Guide: ${PROXY_DOCS_URL})

IMPORTANT: back up ${DATA_DIR}/master.key somewhere safe. Every stored
secret is encrypted with it, and it cannot be recovered if lost.

  Service status: systemctl status ${SERVICE_NAME}
  Logs:           journalctl -u ${SERVICE_NAME} -f
  Settings:       ${DROPIN_PATH} (kept across upgrades)
  Locked out:     sudo APP_DATA_DIR=${DATA_DIR} ${BIN_PATH} recover-admin --username admin
EOF
}

# interactive_output is true only for a human terminal; cloud-init and CI
# capture stdout into logs that must never hold the setup token. Cloud-init
# runs have no TTY, so the TTY check already covers them.
interactive_output() {
	[ -t 1 ] && [ "${CI:-}" != "true" ]
}

print_token_hidden() {
	cat <<EOF
The one-time setup token is not printed here because this output is not an
interactive terminal (it may end up in cloud-init or CI logs). On the server run:
  sudo APP_DATA_DIR=${DATA_DIR} ${BIN_PATH} setup-token
The token file is ${DATA_DIR}/setup-token. Enter the token on the sign-in page.

EOF
}

# best_link asks the installed binary for the best dashboard link. Empty
# output (old binary, no database yet, any failure) keeps the plain links.
best_link() {
	[ -n "$token" ] && [ -n "$PUBLIC_IP" ] || return 0
	APP_DATA_DIR="$DATA_DIR" APP_PUBLIC_HOST="$PUBLIC_IP" APP_HTTP_ADDR=":${DASHBOARD_PORT}" \
		APP_INGRESS_HTTP_ADDR=":${HTTP_PORT}" APP_INGRESS_HTTPS_ADDR=":${HTTPS_PORT}" \
		"$BIN_PATH" setup-token 2>/dev/null | grep -E '^(open|note|next): ' || true
}

# print_template_link only prints text: the id was validated to [a-z0-9-] above.
print_template_link() {
	[ -n "$TEMPLATE_ID" ] || return 0
	tpl_host="${PUBLIC_IP:-<server-ip>}"
	[ "$COEXIST_ACTIVE" -ne 1 ] || tpl_host="127.0.0.1"
	case "$tpl_host" in *:*) tpl_host="[$tpl_host]" ;; esac
	log "After you create the admin account, deploy the ${TEMPLATE_ID} template:"
	log "  ${DASHBOARD_SCHEME}://${tpl_host}:${DASHBOARD_PORT}/apps/new?deploy=1&template=${TEMPLATE_ID}"
	log ""
}

# print_blocked_ports repeats the reachability warning in the closing summary,
# where the earlier one has scrolled away.
print_blocked_ports() {
	[ "$REACH_STATE" = "blocked" ] || return 0
	cat <<EOF
Port(s) ${BLOCKED_PORTS} did not answer from this server's public address.
Open them in your host and provider firewalls before you click "Enable HTTPS".
Until then, use the SSH tunnel above to reach the dashboard.

EOF
}

print_summary() {
	token=""
	token_hidden=0
	[ ! -r "$DATA_DIR/setup-token" ] || token="$(tr -d '[:space:]' <"$DATA_DIR/setup-token")"
	if [ -n "$token" ] && ! interactive_output; then
		token=""
		token_hidden=1
	fi
	if [ "$COEXIST_ACTIVE" -eq 1 ]; then
		print_coexist_summary
		[ "$token_hidden" -ne 1 ] || print_token_hidden
		print_template_link
		return 0
	fi

	log ""
	headline "Levelrail ${VERSION} installed and running."
	log ""
	print_nat_hint
	log "Open the dashboard:"
	if [ -n "$PUBLIC_IP" ]; then
		best="$(best_link)"
		if [ -n "$best" ]; then
			printf '%s\n' "$best" | sed -e 's/^open: /  Best link:  /' -e 's/^note: /  Why not HTTPS:  /' -e 's/^next: /  Next step:  /' | while IFS= read -r l; do log "$l"; done
			log ""
		fi
		# Cloud networks that open only 80 and 443 leave the dashboard port closed, so the tunnel comes first.
		log "  Through an SSH tunnel (works even when only ports 80 and 443 are open):"
		log "    ssh -L ${DASHBOARD_PORT}:127.0.0.1:${DASHBOARD_PORT} <user>@${PUBLIC_IP}"
		log "    then open $(dashboard_link 127.0.0.1)"
		log "  Directly (only if port ${DASHBOARD_PORT} is open in your firewall):"
		log "    $(dashboard_link "$PUBLIC_IP")"
		others="$(local_ips | grep -vxF "$PUBLIC_IP" || true)"
		if [ -n "$others" ]; then
			log ""
			log "Private network address (only reachable from inside that network):"
			for ip in $others; do log "  $(dashboard_link "$ip")"; done
		fi
	else
		found=0
		for ip in $(local_ips); do
			log "  $(dashboard_link "$ip")"
			found=1
		done
		[ "$found" -eq 1 ] || log "  ${DASHBOARD_SCHEME}://<server-ip>:${DASHBOARD_PORT}"
	fi
	log ""
	[ "$token_hidden" -ne 1 ] || print_token_hidden
	if [ -n "$token" ]; then
		cat <<EOF
Create the first admin account with this one-time setup token:
  ${token}
The links above pre-fill it. Print it again any time with:
  sudo APP_DATA_DIR=${DATA_DIR} ${BIN_PATH} setup-token
Or create the admin from a terminal (the password is read from APP_ADMIN_PASSWORD or a prompt):
  APP_SETUP_TOKEN=${token} levelrail-cli setup admin --api-url ${DASHBOARD_SCHEME}://127.0.0.1:${DASHBOARD_PORT}
After enabling HTTPS, run: levelrail-cli settings dashboard-url set --url https://<your-domain>

EOF
	fi
	print_template_link
	cat <<EOF
IMPORTANT: back up ${DATA_DIR}/master.key somewhere safe. Every stored
secret is encrypted with it, and it cannot be recovered if lost.

The dashboard is served over plain HTTP until you enable HTTPS.

EOF
	print_blocked_ports
	sslip_hint
	cat <<EOF

Connect the CLI after you create the admin account. In the dashboard open
"Connect your CLI" and copy the pairing code, then run:
EOF
	if [ "$CLI_PRESENT" -ne 1 ]; then
		log "  $(cli_get_hint)"
	fi
	cat <<EOF
  levelrail-cli login --api-url ${DASHBOARD_SCHEME}://${PUBLIC_IP:-<server-ip>}:${DASHBOARD_PORT} --code <XXXX-XXXX>
The same login works from your own machine after installing the CLI there.
A new device may need approval. With no token yet, approve it on this server:
  sudo APP_DATA_DIR=${DATA_DIR} ${BIN_PATH} approve-signin <request id> --match <number>

  Service status: systemctl status ${SERVICE_NAME}
  Logs:           journalctl -u ${SERVICE_NAME} -f
  Data directory: ${DATA_DIR}
  Upgrade:        sudo sh install.sh upgrade (fresh download from the latest GitHub release, verified)
  Uninstall:      sudo sh install.sh uninstall (same script)
  Locked out:     sudo APP_DATA_DIR=${DATA_DIR} ${BIN_PATH} recover-admin --username admin
EOF
}

# sslip_hint explains the zero-DNS HTTPS path when the public address is a
# plain IPv4: <dashed-ip>.sslip.io already resolves to it.
sslip_hint() {
	case "$PUBLIC_IP" in "" | *[!0-9.]*) return 0 ;; esac
	dashed="$(printf '%s' "$PUBLIC_IP" | tr '.' '-')"
	cat <<EOF
Free HTTPS with no DNS setup: https://${dashed}.sslip.io already points at
this server. In the dashboard, open Domains and click "Enable HTTPS" to get
a real Let's Encrypt certificate for it (ports 80 and 443 must be open), or:
  levelrail-cli settings ingress https enable --email you@example.com
Until HTTPS is enabled that https address has no certificate at all, so a
browser shows a connection error, not a warning page. Keep using the http
link above until then.
Port 80 does not redirect to https until a certificate exists; it shows a
note instead. If port ${DASHBOARD_PORT} is closed, use the SSH tunnel above.
EOF
}

# write_upgrade_marker leaves who ran this and how for the control plane's
# next boot, which records it in upgrade history and deletes the file. Never
# fatal: history is a convenience, not a precondition.
write_upgrade_marker() {
	method="$1"
	who="${SUDO_USER:-$(id -un 2>/dev/null || echo unknown)}"
	who="$(printf '%s' "$who" | tr -cd 'A-Za-z0-9._@-')"
	chan="$(printf '%s' "${LEVELRAIL_CHANNEL:-}" | tr -cd '[:lower:]')"
	when="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
	mkdir -p "$DATA_DIR" 2>/dev/null || return 0
	(
		umask 077
		printf '{"to_version":"%s","initiator":"%s","method":"%s","channel":"%s","written_at":"%s"}\n' \
			"$VERSION" "${who:-unknown}" "$method" "$chan" "$when" >"$DATA_DIR/upgrade-context.json.tmp" &&
			mv "$DATA_DIR/upgrade-context.json.tmp" "$DATA_DIR/upgrade-context.json"
	) 2>/dev/null || warn "could not record who ran this upgrade for the upgrade history"
}

# do_check is the read-only readiness report: the preflight rows, then the
# recommended install mode and the exact next command. It changes nothing.
do_check() {
	load_settings
	preflight
	url="https://github.com/glincker/levelrail/releases/latest/download/install.sh"
	domain_arg=""
	[ -z "$DOMAIN_HINT" ] || domain_arg=" --domain ${DOMAIN_HINT}"
	log ""
	if [ "$PREFLIGHT_FAILS" -gt 0 ]; then
		log "${PREFLIGHT_FAILS} check(s) failed: fix the FAIL rows above first."
		log "$SUPPORTED_HOSTS"
		exit 1
	fi
	if [ -x "$BIN_PATH" ] && service_active; then
		installed="$(installed_version)"
		log "${SERVICE_NAME} is already installed and running${installed:+ (${installed})}, and holds its own ports."
		log "Upgrade with:"
		log "  sudo sh install.sh upgrade (download ${url} and checksums.txt first, verify)"
		return 0
	fi
	if [ "$COEXIST_ACTIVE" -eq 1 ] || [ "$COEXIST" -eq 1 ]; then
		log "Recommended mode: behind your existing proxy (ingress ${COEXIST_HTTP_PORT}/${COEXIST_HTTPS_PORT}, dashboard on loopback)."
		for port in 80 443; do
			if port_listening "$port" && ! service_active; then log "  port ${port} is held by $(port_holders "$port")"; fi
		done
		log "Next step:"
		log "  sudo sh install.sh --coexist${domain_arg} (download ${url} and checksums.txt first, verify)"
		[ -z "$DOMAIN_HINT" ] || log "  then: levelrail-cli proxy --domain ${DOMAIN_HINT} --verify"
	else
		log "Recommended mode: own ports (80/443 are free, automatic HTTPS)."
		log "Next step:"
		if [ -n "$DOMAIN_HINT" ]; then log "  sudo sh install.sh${domain_arg} (download ${url} and checksums.txt first, verify)"; else log "  sudo sh install.sh (download ${url} and checksums.txt first, verify)"; fi
	fi
}

# installed_version prints the installed release tag, or nothing if unknown.
installed_version() {
	supports_version "$BIN_PATH" || return 0
	"$BIN_PATH" version 2>/dev/null | awk '{ print $1; exit }'
}

CLI_PRESENT=0
CLI_SITE_URL="https://github.com/glincker/levelrail/releases/latest/download/install-cli.sh"
CLI_INSTALLER_URL="${LEVELRAIL_CLI_INSTALLER_URL:-$CLI_SITE_URL}"

# verify_cli_script checks the downloaded CLI installer against the release
# checksums.txt (signature checked first). A missing entry or a mismatch blocks
# the run; LEVELRAIL_SKIP_CHECKSUM=1 allows a missing entry outside require mode.
verify_cli_script() {
	script="$1"
	[ "$VERIFY_MODE" != "off" ] || return 0
	cli_base="https://github.com/${REPO}/releases/download/${VERSION}"
	[ -z "${LEVELRAIL_RELEASE_BASE_URL:-}" ] || cli_base="$(mirror_release_base)"
	cli_proto="$HTTPS_ONLY"
	case "$cli_base" in
	https://*) ;;
	http://*)
		[ "${LEVELRAIL_INSECURE_MIRROR:-}" = "1" ] || return 1
		cli_proto="=http"
		;;
	*) return 1 ;;
	esac
	cli_sums="${script}.checksums"
	cli_expected=""
	if curl -fsSL --proto "$cli_proto" --tlsv1.2 --connect-timeout 10 --max-time 60 -o "$cli_sums" "${cli_base}/checksums.txt" 2>/dev/null; then
		verify_signature "$cli_sums" "$cli_base" "$cli_proto"
		cli_expected="$(grep " install-cli.sh\$" "$cli_sums" | awk '{ print $1 }')"
	fi
	rm -f "$cli_sums" "${cli_sums}.sigstore.json"
	if [ -z "$cli_expected" ]; then
		if [ "${LEVELRAIL_SKIP_CHECKSUM:-}" = "1" ] && [ "$VERIFY_MODE" != "require" ]; then
			warn "install-cli.sh has no checksum entry for ${VERSION}, running it unverified because LEVELRAIL_SKIP_CHECKSUM=1"
			return 0
		fi
		warn "install-cli.sh has no checksum entry for ${VERSION}, not running it"
		return 1
	fi
	if [ "$(sha256sum "$script" | awk '{ print $1 }')" != "$cli_expected" ]; then
		warn "install-cli.sh does not match the release checksum, not running it"
		return 1
	fi
	log "CLI installer checksum verified."
}

# fetch_cli_script downloads the CLI installer to $1. An explicit override URL is
# used as is; otherwise the release asset is preferred so the script matches the
# installed version. Without the asset, auto mode falls back to the site copy and
# require mode refuses.
fetch_cli_script() {
	dest="$1"
	if [ -n "${LEVELRAIL_CLI_INSTALLER_URL:-}" ]; then
		curl -fsSL --proto "$HTTPS_ONLY" --tlsv1.2 --connect-timeout 10 --max-time 30 -o "$dest" "$CLI_INSTALLER_URL" 2>/dev/null
		return
	fi
	asset_base="https://github.com/${REPO}/releases/download/${VERSION}"
	[ -z "${LEVELRAIL_RELEASE_BASE_URL:-}" ] || asset_base="$(mirror_release_base)"
	asset_proto="$HTTPS_ONLY"
	case "$asset_base" in
	http://*) [ "${LEVELRAIL_INSECURE_MIRROR:-}" != "1" ] || asset_proto="=http" ;;
	esac
	if curl -fsSL --proto "$asset_proto" --tlsv1.2 --connect-timeout 10 --max-time 30 -o "$dest" "${asset_base}/install-cli.sh" 2>/dev/null; then
		return 0
	fi
	if [ "$VERIFY_MODE" = "require" ]; then
		warn "APP_INSTALL_VERIFY=require and ${VERSION} publishes no install-cli.sh release asset, not falling back to ${CLI_SITE_URL}"
		return 1
	fi
	warn "${VERSION} publishes no install-cli.sh release asset, falling back to ${CLI_SITE_URL} (not checksum-verified against this release)"
	curl -fsSL --proto "$HTTPS_ONLY" --tlsv1.2 --connect-timeout 10 --max-time 30 -o "$dest" "$CLI_SITE_URL" 2>/dev/null
}

local_server_binary() { [ -n "${LEVELRAIL_BINARY_FILE:-}${LEVELRAIL_BINARY_URL:-}" ]; }

# A released CLI can differ from a locally built server, so never point there for one.
cli_get_hint() {
	if local_server_binary; then
		printf 'take levelrail-cli from the same build as the server and re-run with LEVELRAIL_CLI_BINARY_FILE=PATH'
	else
		printf 'download install-cli.sh from the latest GitHub release, verify it against checksums.txt, then run sudo sh install-cli.sh'
	fi
}

install_local_cli() {
	cli_dir="${LEVELRAIL_CLI_INSTALL_DIR:-/usr/local/bin}"
	if [ ! -f "$LEVELRAIL_CLI_BINARY_FILE" ] || ! mkdir -p "$cli_dir" ||
		! install -m 0755 "$LEVELRAIL_CLI_BINARY_FILE" "${cli_dir}/levelrail-cli"; then
		warn "levelrail-cli was not installed from ${LEVELRAIL_CLI_BINARY_FILE}"
		return 0
	fi
	CLI_PRESENT=1
	[ -e "${cli_dir}/lrail" ] || [ -L "${cli_dir}/lrail" ] || ln -s levelrail-cli "${cli_dir}/lrail"
	log "Installed levelrail-cli from ${LEVELRAIL_CLI_BINARY_FILE} (not signature or checksum verified)."
}

# install_cli reuses install-cli.sh so the CLI gets the same checksum and
# signature checks as the server binary. Never fatal: the server is already up.
install_cli() {
	cli_hint="download ${CLI_INSTALLER_URL}, verify it against checksums.txt, then run sudo sh install-cli.sh"
	[ "${LEVELRAIL_INSTALL_CLI:-1}" != "0" ] || return 0
	if [ -n "${LEVELRAIL_CLI_BINARY_FILE:-}" ]; then
		install_local_cli
		return 0
	fi
	if [ "$OFFLINE" -eq 1 ]; then
		log "Offline install: levelrail-cli is not downloaded. Install it from a connected machine."
		return 0
	fi
	if local_server_binary; then
		# A local-binary install skips the CLI download; say so only when none is present.
		if command -v levelrail-cli >/dev/null 2>&1; then
			CLI_PRESENT=1
			log "levelrail-cli already present at $(command -v levelrail-cli), left unchanged."
		else
			log "Local-binary install: levelrail-cli not installed. To add it, $(cli_get_hint)."
		fi
		return 0
	fi
	cli_script="$(mktemp)"
	if ! fetch_cli_script "$cli_script"; then
		rm -f "$cli_script"
		warn "levelrail-cli was not installed"
		log "levelrail-cli not installed: run ${cli_hint}"
		return 0
	fi
	if verify_cli_script "$cli_script" &&
		LEVELRAIL_VERSION="$VERSION" LEVELRAIL_CLI_INSTALL_DIR="${LEVELRAIL_CLI_INSTALL_DIR:-/usr/local/bin}" sh "$cli_script"; then
		rm -f "$cli_script"
		CLI_PRESENT=1
		return 0
	fi
	rm -f "$cli_script"
	warn "levelrail-cli was not installed"
	log "levelrail-cli not installed: run ${cli_hint}"
}

# is_fresh_install is true when no unit, guard setting or database exists yet.
# Called before anything is written, so a re-run on a live host stays an upgrade.
is_fresh_install() {
	[ ! -f "$UNIT_PATH" ] && [ ! -f "${DATA_DIR}/docker-guard.json" ] && [ -z "$(ls -A "$DATA_DIR" 2>/dev/null)" ]
}

# seed_docker_guard makes a new install enforce the Docker guard; existing
# hosts keep the audit default. A setting already saved or an env pin wins.
seed_docker_guard() {
	[ "$RUNTIME" != "podman" ] || return 0
	mkdir -p "$DATA_DIR"
	printf '{\n  "mode": "enforce"\n}\n' >"${DATA_DIR}/docker-guard.json"
	chmod 600 "${DATA_DIR}/docker-guard.json"
}

# swap_needed is true on a Linux host under LOW_RAM_MB with no active swap and
# no swap line in fstab. levelrail-cli swap re-checks and has the last word.
swap_needed() {
	[ "$(uname -s)" = "Linux" ] || return 1
	mem_kb="$(awk '/^MemTotal:/ { print $2 }' /proc/meminfo 2>/dev/null || echo 0)"
	swap_kb="$(awk '/^SwapTotal:/ { print $2 }' /proc/meminfo 2>/dev/null || echo 0)"
	SWAP_RAM_MB=$((${mem_kb:-0} / 1024))
	[ "$SWAP_RAM_MB" -gt 0 ] && [ "$SWAP_RAM_MB" -lt "$LOW_RAM_MB" ] || return 1
	[ "${swap_kb:-0}" -eq 0 ] || return 1
	! awk '$1 !~ /^#/ && $3 == "swap" { found = 1 } END { exit !found }' /etc/fstab 2>/dev/null
}

# offer_swap asks once, on a real terminal only. A piped install without
# --swap never prompts and never creates swap.
offer_swap() {
	[ "$SWAP_CHOICE" != "0" ] || return 0
	swap_needed || return 0
	[ -n "$SWAP_SIZE_MB" ] || SWAP_SIZE_MB="$SWAP_RAM_MB"
	if [ "$SWAP_CHOICE" = "1" ]; then
		SWAP_APPROVED=1
		return 0
	fi
	if ! { [ -t 1 ] && [ -r /dev/tty ] && [ -w /dev/tty ] && (: </dev/tty) 2>/dev/null; }; then
		log "Low memory host (${SWAP_RAM_MB} MB, no swap). Re-run with --swap to add a swap file, or see docs/installing.md (small servers)."
		return 0
	fi
	printf 'This host has %s MB of RAM and no swap. Create a %s MB swap file after install? [y/N] ' "$SWAP_RAM_MB" "$SWAP_SIZE_MB" >/dev/tty
	swap_answer=""
	read -r swap_answer </dev/tty || swap_answer=""
	case "$swap_answer" in
	y | Y | yes | YES | Yes) SWAP_APPROVED=1 ;;
	*) log "Skipping swap. Later: sudo levelrail-cli swap --apply" ;;
	esac
}

# apply_swap hands an approved swap to levelrail-cli, which refuses when any
# swap, fstab swap line or swap file path already exists.
apply_swap() {
	[ "$SWAP_APPROVED" -eq 1 ] || return 0
	if ! command -v levelrail-cli >/dev/null 2>&1; then
		warn "levelrail-cli is not installed, so swap was not created. Run: sudo levelrail-cli swap --apply"
		return 0
	fi
	if levelrail-cli swap --apply --size-mb "$SWAP_SIZE_MB"; then
		return 0
	fi
	warn "swap was not created. Run 'levelrail-cli swap' to see why."
}

do_install() {
	[ -n "$SOCKET_ACTIVATION" ] || SOCKET_ACTIVATION=1
	load_settings
	FRESH_INSTALL=0
	if is_fresh_install; then FRESH_INSTALL=1; fi
	preflight
	offer_swap
	ensure_runtime
	install_binary
	write_brand
	ensure_dropin
	write_restart_policy
	apply_protection
	[ "$FRESH_INSTALL" -eq 0 ] || seed_docker_guard
	write_unit
	sockets_stale=0
	if [ "$SOCKET_ACTIVATION" = "1" ]; then
		! socket_ports_stale || sockets_stale=1
		write_socket_units
	fi
	configure_ufw
	open_node_ports
	systemctl daemon-reload
	systemctl enable "$SERVICE_NAME" >/dev/null 2>&1
	if [ "$SOCKET_ACTIVATION" = "1" ]; then
		[ "$sockets_stale" -eq 0 ] || stop_sockets
		systemctl enable --now "$HTTP_SOCKET_UNIT" "$HTTPS_SOCKET_UNIT" >/dev/null 2>&1
	fi
	write_upgrade_marker "install.sh install"
	systemctl restart "$SERVICE_NAME"
	wait_healthy
	discover_public_ip
	reachability_test
	install_cli
	apply_swap
	print_cloud_rules
	enable_https_after_healthy
	print_summary
	telemetry_remember
	telemetry_notice
	telemetry_send install "$VERSION"
}

do_upgrade() {
	[ -x "$BIN_PATH" ] || fatal "${BIN_PATH} not found, nothing to upgrade. Run the installer without arguments first."
	require_curl
	detect_arch
	[ -n "$GOARCH" ] || fatal "unsupported architecture: $(uname -m)"
	load_settings
	[ "$COEXIST" -eq 0 ] || apply_coexist
	sockets_stale=0
	if socket_ports_stale; then
		sockets_stale=1
		[ -n "$SOCKET_ACTIVATION" ] || SOCKET_ACTIVATION=1
	fi
	warn_taken_ports
	warn_unit_drift
	open_node_ports
	pre_upgrade_bin="${BIN_PATH}.pre-upgrade"
	cp -p "$BIN_PATH" "$pre_upgrade_bin"
	install_binary
	if [ "$SAME_BINARY" -eq 1 ] && [ -z "$SOCKET_ACTIVATION" ] && [ "$COEXIST" -eq 0 ] && [ "$SETTINGS_CHANGED" -eq 0 ] && ! settings_requested && service_active; then
		rm -f "$pre_upgrade_bin"
		drop_engine_backups
		apply_protection
		[ "$PROTECT_CHANGED" -eq 0 ] || systemctl daemon-reload
		log "Already on ${VERSION}, nothing to do."
		return 0
	fi
	ensure_dropin
	write_restart_policy
	apply_protection
	case "$SOCKET_ACTIVATION" in
	1)
		[ "$UNIT_DRIFTED" -eq 0 ] || cp -p "$UNIT_PATH" "${UNIT_PATH}.pre-upgrade"
		write_unit
		write_socket_units
		systemctl daemon-reload
		systemctl stop "$SERVICE_NAME" >/dev/null 2>&1 || true
		[ "$sockets_stale" -eq 0 ] || stop_sockets
		systemctl enable --now "$HTTP_SOCKET_UNIT" "$HTTPS_SOCKET_UNIT" >/dev/null 2>&1
		;;
	0)
		[ "$UNIT_DRIFTED" -eq 0 ] || cp -p "$UNIT_PATH" "${UNIT_PATH}.pre-upgrade"
		remove_socket_units
		write_unit
		;;
	*) [ -f "$UNIT_PATH" ] || write_unit ;;
	esac
	systemctl daemon-reload
	write_upgrade_marker "install.sh upgrade"
	systemctl restart "$SERVICE_NAME"
	log "Waiting for the control plane to come up..."
	healthy_within || rollback_failed_upgrade "$pre_upgrade_bin"
	rm -f "$pre_upgrade_bin"
	drop_engine_backups
	log "Control plane is healthy."
	log "Upgraded to ${VERSION}."
	telemetry_remember
	telemetry_send upgrade "$VERSION"
}

do_retain() {
	require_curl
	[ -x "$BIN_PATH" ] || fatal "${BIN_PATH} not found. Run the installer without arguments first."
	supports_retain "$BIN_PATH" || fatal "the installed ${BINARY_NAME} predates release retention. Upgrade it first (install.sh upgrade), then retain."
	[ -n "${LEVELRAIL_VERSION:-}" ] || fatal "set LEVELRAIL_VERSION=vX.Y.Z to the release you want to roll back to"
	detect_arch
	[ -n "$GOARCH" ] || fatal "unsupported architecture: $(uname -m)"
	tmp_dir="$(mktemp -d)"
	trap 'rm -rf "$tmp_dir" "${BUNDLE_DIR:-}"' EXIT
	fetch_binary "$tmp_dir/$BINARY_NAME"
	schema=-1
	probed="$(binary_schema "$tmp_dir/$BINARY_NAME")"
	[ -z "$probed" ] || schema="$probed"
	if [ "$schema" -lt 0 ] && [ -z "${LEVELRAIL_BINARY_FILE:-}${LEVELRAIL_BINARY_URL:-}" ] &&
		curl -fsSL --proto "$proto" --tlsv1.2 --connect-timeout 10 --max-time 30 -o "$tmp_dir/manifest.json" "${base_url}/release-manifest.json" 2>/dev/null; then
		found="$(sed -n 's/.*"schema_version": *\([0-9][0-9]*\).*/\1/p' "$tmp_dir/manifest.json" | head -n 1)"
		[ -z "$found" ] || schema="$found"
	fi
	mkdir -p "$RELEASES_DIR"
	"$BIN_PATH" retain --version "$VERSION" --file "$tmp_dir/$BINARY_NAME" --schema-version "$schema" --releases-dir "$RELEASES_DIR"
	installed="$(binary_schema "$BIN_PATH")"
	if [ "$schema" -ge 0 ] && [ -n "$installed" ] && [ "$schema" -lt "$installed" ]; then
		warn "rollback to ${VERSION} is blocked by the database schema (database ${installed}, ${VERSION} supports ${schema}). Rolling back needs a backup taken on that schema: sudo ${BINARY_NAME} rollback --to ${VERSION} --restore-backup NAME"
		return 0
	fi
	log "Next, on this host: sudo ${BINARY_NAME} rollback --to ${VERSION}"
}

do_install_cosign() {
	detect_arch
	[ -n "$GOARCH" ] || fatal "unsupported architecture: $(uname -m)"
	ensure_cosign strict
}

do_uninstall() {
	cli_path="${LEVELRAIL_CLI_INSTALL_DIR:-/usr/local/bin}/levelrail-cli"
	if [ ! -f "$UNIT_PATH" ] && [ ! -e "$BIN_PATH" ] && [ ! -d "$RELEASES_DIR" ] && [ ! -e "$cli_path" ] && { [ "$PURGE" -eq 0 ] || { [ ! -d "$DATA_DIR" ] && [ ! -d "$DROPIN_DIR" ]; }; }; then
		log "Nothing to remove: no ${SERVICE_NAME} installation found on this host."
		return 0
	fi
	# Before removal: the version and any endpoint in the unit are gone afterwards.
	detect_arch
	telemetry_send uninstall "$(installed_version)"
	close_ports "$FIREWALL_RECORD"
	if [ -f "$UNIT_PATH" ]; then
		systemctl disable --now "$SERVICE_NAME" >/dev/null 2>&1 || true
		remove_socket_units
		rm -f "$UNIT_PATH" "$DROPIN_PATH" "$RESTART_POLICY_PATH" "$PROTECT_PATH"
		rmdir "$DROPIN_DIR" 2>/dev/null || true
		systemctl daemon-reload
	fi
	cli_dir="${cli_path%/*}"
	# lrail is ours only when it links to the CLI.
	case "$(readlink "${cli_dir}/lrail" 2>/dev/null || true)" in
	levelrail-cli | "$cli_path") rm -f "${cli_dir}/lrail" ;;
	esac
	rm -f "$BIN_PATH" "${BIN_PATH}.pre-upgrade" "$cli_path" "${cli_dir}/levelrail-mcp"
	for f in levelrail-core levelrail-core.sig levelrail-core.version levelrail-core.error; do
		rm -f "${INSTALL_DIR:?}/${f:?}" "${INSTALL_DIR:?}/${f:?}.prev"
	done
	case "$RELEASES_DIR" in
	"" | / | /usr | /usr/local | /usr/local/bin | /var | /etc | /home | /root) fatal "refusing to delete suspicious releases dir: '$RELEASES_DIR'" ;;
	esac
	rm -rf "$RELEASES_DIR"
	log "Removed the ${SERVICE_NAME} service, ${BIN_PATH}, ${cli_path} and the retained releases in ${RELEASES_DIR}."
	if [ "$PURGE" -eq 1 ]; then
		case "$DATA_DIR" in
		"" | / | /var | /var/lib | /usr | /etc | /home | /root) fatal "refusing to delete suspicious data dir: '$DATA_DIR'" ;;
		esac
		rm -rf "$DATA_DIR"
		log "Deleted ${DATA_DIR}."
		remove_link_user
		# Left over drop-ins would silently apply to the next install.
		if [ -d "$DROPIN_DIR" ]; then
			rm -rf "$DROPIN_DIR"
			systemctl daemon-reload >/dev/null 2>&1 || true
			log "Deleted ${DROPIN_DIR}, including hand-written drop-ins."
		fi
		if [ -e "$COSIGN_MARK" ]; then
			rm -f "$COSIGN_BIN" "$COSIGN_MARK"
			log "Removed ${COSIGN_BIN}, which this installer installed."
		fi
	else
		log "Kept ${DATA_DIR} (database, master key, certificates). Re-run with --purge to delete it."
		[ ! -d "$DROPIN_DIR" ] || log "Kept your own drop-ins in ${DROPIN_DIR}, they apply to the next install. --purge deletes them."
	fi
	log "Docker and any app containers it runs were left untouched."
}

# plan_version prints the release a real run would pick. The lookup is a
# read-only GET, and a failure is reported instead of aborting the plan.
plan_version() {
	if [ -n "${LEVELRAIL_BINARY_FILE:-}" ]; then
		printf 'local file %s (not signature or checksum verified)' "$LEVELRAIL_BINARY_FILE"
		return 0
	fi
	if [ -n "${LEVELRAIL_BINARY_URL:-}" ]; then
		printf 'binary from %s' "$LEVELRAIL_BINARY_URL"
		return 0
	fi
	pv="$( (resolve_version >/dev/null 2>&1 && printf '%s' "$VERSION") || true)"
	if [ -n "$pv" ]; then printf '%s' "$pv"; else printf 'the newest release (the lookup failed here, it is retried on a real run)'; fi
}

plan_common() {
	detect_arch
	[ -n "$GOARCH" ] || fatal "unsupported architecture: $(uname -m)"
	load_settings
	[ "$COEXIST" -eq 0 ] || apply_coexist
	log "Dry run: ${MODE}. Nothing is downloaded, written, started or removed, and no root is needed."
	log ""
}

plan_install_like() {
	[ -n "$SOCKET_ACTIVATION" ] || SOCKET_ACTIVATION=1
	plan_common
	log "Version:          $(plan_version) (linux/${GOARCH})"
	log "Binary:           ${BIN_PATH}"
	log "Data directory:   ${DATA_DIR}"
	log "Ports:            dashboard ${DASHBOARD_BIND:-0.0.0.0}:${DASHBOARD_PORT}, ingress HTTP ${HTTP_PORT}, HTTPS ${HTTPS_PORT}"
	[ "$COEXIST_ACTIVE" -eq 0 ] || log "Mode:             coexist (dashboard on loopback, another proxy keeps 80/443)"
	log "Profile:          ${SERVER_PROFILE:-standard}"
	log "Container runtime: ${RUNTIME_CHOICE}$(command -v docker >/dev/null 2>&1 || printf ' (Docker is installed if missing)')"
	[ "$MODE" != "install" ] || [ "$NO_COSIGN" -eq 1 ] || log "Cosign:           ${COSIGN_BIN} is installed if missing"
	if [ "$MODE" = "install" ]; then
		if local_server_binary && [ -z "${LEVELRAIL_CLI_BINARY_FILE:-}" ]; then
			log "CLI:              not installed with a local server binary (set LEVELRAIL_CLI_BINARY_FILE)"
		else
			log "CLI:              levelrail-cli is installed next to the binary"
		fi
	fi
	[ "$MODE" != "upgrade" ] || log "Rollback copies:  previous binaries are kept in ${RELEASES_DIR} (last 3)"
	[ -z "$TEMPLATE_ID" ] || log "Template:         ${TEMPLATE_ID} (only changes the final message)"
	log "Host firewall:    opens $(node_port_specs) only if ufw or firewalld is already active (LEVELRAIL_OPEN_NODE_PORTS=0 skips)"
	log ""
	log "Files that would be written:"
	log "  ${UNIT_PATH}"
	if [ "$SOCKET_ACTIVATION" = "1" ]; then
		log "  /etc/systemd/system/${HTTP_SOCKET_UNIT} (listens on ${HTTP_PORT})"
		log "  /etc/systemd/system/${HTTPS_SOCKET_UNIT} (listens on ${HTTPS_PORT})"
	fi
	log "  ${DROPIN_PATH}, ${RESTART_POLICY_PATH}"
	[ "${LEVELRAIL_PROTECT:-1}" = "0" ] || log "  ${PROTECT_PATH}"
	log ""
	log "The systemd unit would be:"
	render_unit
	log ""
	log "Then: systemctl daemon-reload, enable and restart ${SERVICE_NAME}, wait for it to become healthy."
}

plan_uninstall() {
	cli_path="${LEVELRAIL_CLI_INSTALL_DIR:-/usr/local/bin}/levelrail-cli"
	log "Dry run: uninstall. Nothing is removed, and no root is needed."
	log ""
	log "Would stop and disable ${SERVICE_NAME}, then remove:"
	log "  ${UNIT_PATH}, the socket units, and the installer's drop-ins in ${DROPIN_DIR}"
	log "  ${BIN_PATH} and ${BIN_PATH}.pre-upgrade"
	log "  ${cli_path}, its lrail link, and ${cli_path%/*}/levelrail-mcp"
	log "  ${RELEASES_DIR} (retained releases)"
	log "  the firewall rules listed in ${FIREWALL_RECORD}, if any"
	log ""
	log "Would keep: Docker and every app container it runs."
	if [ "$PURGE" -eq 1 ]; then
		log "--purge would also delete ${DATA_DIR} (database, master key, certificates, all app and deploy state)."
		log "--purge would also delete all of ${DROPIN_DIR}, including hand-written drop-ins."
		[ ! -e "$COSIGN_MARK" ] || log "--purge would also remove ${COSIGN_BIN}, which this installer installed."
	else
		log "Would keep: ${DATA_DIR} (database, master key, certificates). --purge would delete it."
		log "Would keep: your own drop-ins in ${DROPIN_DIR}. --purge would delete them."
	fi
}

dry_run_plan() {
	case "$MODE" in
	install | upgrade) plan_install_like ;;
	uninstall) plan_uninstall ;;
	esac
}

if [ "$DRY_RUN" -eq 1 ]; then
	case "$MODE" in
	install | upgrade | uninstall)
		dry_run_plan
		exit 0
		;;
	esac
fi

case "$MODE" in
install) do_install ;;
check) do_check ;;
upgrade) do_upgrade ;;
retain) do_retain ;;
protect) do_protect ;;
install-cosign) do_install_cosign ;;
uninstall) do_uninstall ;;
esac
