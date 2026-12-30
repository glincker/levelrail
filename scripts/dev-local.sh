#!/usr/bin/env bash
# Runs a local control plane (dev mode, login dev/dev) plus the Vite dev server
# from this worktree so new features can be seen as they merge.
#
# Usage: scripts/dev-local.sh start|stop|restart|status|watch
# watch = start, then rebuild and restart only the API when a .go file changes
# (the web side already hot-reloads through Vite). A failed build keeps the old
# server running in start, restart and watch. LOCAL_WATCH_INTERVAL sets the poll seconds (default 2).
# UI http://127.0.0.1:5173, API http://127.0.0.1:8080, login dev/dev.
# Data and logs live in ${LOCAL_DATA_DIR:-$HOME/levelrail-local-data}.

set -uo pipefail

repo_root="$(git rev-parse --show-toplevel)"
dir="${LOCAL_DATA_DIR:-$HOME/levelrail-local-data}"
api_port="${LOCAL_API_PORT:-8080}"
web_port="${LOCAL_WEB_PORT:-5173}"
# Distinct ports: equal ingress addresses give one plain HTTP listener, and https app links fail.
ingress_http_port="${LOCAL_INGRESS_HTTP_PORT:-$((api_port + 1000))}"
ingress_https_port="${LOCAL_INGRESS_HTTPS_PORT:-$((api_port + 2000))}"
mkdir -p "$dir"

listening() { lsof -iTCP:"$1" -sTCP:LISTEN -t 2>/dev/null; }

stop_port() {
	local pid _
	pid="$(listening "$1")"
	[ -n "$pid" ] || return 0
	kill $pid 2>/dev/null
	# The server drains with no grace limit, so wait for the port and then force it:
	# a new server started while the old one still holds the port never binds.
	for _ in $(seq 1 20); do
		[ -z "$(listening "$1")" ] && return 0
		sleep 0.5
	done
	kill -9 $pid 2>/dev/null
	sleep 0.5
}

stop_api() { stop_port "$api_port"; }

stop() {
	stop_port "$api_port"
	stop_port "$web_port"
}

# build_binary compiles the control plane to $1. A linked worktree stamps the
# primary checkout's commit into the build, so name the real one.
build_binary() {
	local ver; ver="${LOCAL_VERSION_BASE:-v0.8.0}-dev.$(git -C "$repo_root" rev-parse --short HEAD)"
	# -buildvcs=false: a linked worktree of a bare repo fails VCS stamping.
	(cd "$repo_root" && go build -buildvcs=false -ldflags "-X github.com/glincker/levelrail/internal/version.Version=$ver" -o "$1" ./cmd/levelrail)
}

# build_next builds to levelrail.next so a failed build leaves the running servers alone.
build_next() {
	SECONDS=0
	if ! build_binary "$dir/levelrail.next"; then
		echo "dev-local: build failed, running servers left untouched" >&2
		return 1
	fi
	echo "dev-local: built in ${SECONDS}s"
}

# prepare_dev_egress builds the plugin egress sidecar image from this checkout so cloud
# provider plugins can run under strict proxy egress. It is tagged by binary hash and
# only rebuilt when the binary changes. On macOS the policy channel also moves to docker exec
# because Docker Desktop cannot carry a unix socket through a bind mount.
egress_image="${APP_PLUGIN_EGRESS_IMAGE:-}"
egress_control=""
rpc_control=""
prepare_dev_egress() {
	[ -z "$egress_image" ] || return 0
	command -v docker >/dev/null 2>&1 && docker info >/dev/null 2>&1 || return 0
	local arch bin tag edir="$dir/egress-dev"
	arch="$(docker version --format '{{.Server.Arch}}' 2>/dev/null)"
	case "$arch" in aarch64) arch=arm64 ;; x86_64) arch=amd64 ;; esac
	[ -n "$arch" ] || return 0
	mkdir -p "$edir"
	bin="$edir/levelrail-linux"
	(cd "$repo_root" && CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -buildvcs=false -ldflags "-s -w" -o "$bin" ./cmd/levelrail) || { echo "dev-local: egress image build skipped (go build failed)" >&2; return 0; }
	tag="levelrail-dev-egress:$(shasum -a 256 "$bin" | cut -c1-12)"
	if ! docker image inspect "$tag" >/dev/null 2>&1; then
		printf 'FROM scratch\nCOPY levelrail-linux /app/levelrail\nENTRYPOINT ["/app/levelrail"]\n' >"$edir/Dockerfile"
		docker build -q -t "$tag" "$edir" >/dev/null || { echo "dev-local: egress image build skipped (docker build failed)" >&2; return 0; }
	fi
	egress_image="$tag"
	[ "$(uname -s)" != "Darwin" ] || { egress_control="exec"; rpc_control="exec"; }
	echo "dev-local: plugin egress sidecar image $tag${egress_control:+ (policy channel via docker exec on macOS)}"
}

# rotate_dev_login_token writes a fresh dev-login token (mode 0600, outside the repo) on every API start.
rotate_dev_login_token() {
	local f="$dir/dev-login-token"
	(umask 077 && LC_ALL=C tr -dc 'A-Za-z0-9' </dev/urandom | head -c 48 >"$f")
	chmod 600 "$f"
}

dev_login_token() {
	cat "$dir/dev-login-token"
}

start_api() {
	rotate_dev_login_token
	# Env-gated experimental features are not on the Beta features page; turn them
	# on locally so work in progress is visible. LOCAL_EXPERIMENTAL overrides.
	# APP_PUBLIC_HOST=localhost gives <app>.localhost links, which browsers resolve to
	# this machine with no DNS or hosts edit (a loopback sslip name is refused as non-public).
	# APP_MAIL_DEMO=1 serves fake mail data (dev mode only); LOCAL_MAIL_DEMO=0 opts out.
	(cd "$repo_root" && APP_EXPERIMENTAL="${LOCAL_EXPERIMENTAL:-load-balancer,ai-models,iac,access-roles,global-environments,ai-control,mail}" \
		APP_DEV_MODE=1 APP_MAIL_DEMO="${LOCAL_MAIL_DEMO:-1}" APP_DEV_FIXTURES_FILE="$repo_root/test/fixtures/dev-fixtures.yml" \
		APP_DATA_DIR="$dir/data" APP_HTTP_ADDR="127.0.0.1:$api_port" APP_AGENT_ADDR="127.0.0.1:0" \
		APP_INGRESS_HTTP_ADDR="127.0.0.1:$ingress_http_port" APP_INGRESS_HTTPS_ADDR="127.0.0.1:$ingress_https_port" \
		APP_PLUGIN_EGRESS_IMAGE="$egress_image" APP_PLUGIN_EGRESS_CONTROL="$egress_control" APP_PLUGIN_RPC_CONTROL="$rpc_control" \
		APP_PUBLIC_HOST="${LOCAL_PUBLIC_HOST:-localhost}" APP_DEV_LOGIN_TOKEN="$(dev_login_token)" \
		nohup "$dir/levelrail" >"$dir/server.log" 2>&1 &)
}

wait_api() {
	local _
	for _ in $(seq 1 60); do
		curl -fsS -o /dev/null "http://127.0.0.1:$api_port/api/v1/brand" 2>/dev/null && return 0
		sleep 0.5
	done
	return 1
}

# bring_up swaps the built binary into place and starts the API and the web dev server.
bring_up() {
	mv "$dir/levelrail.next" "$dir/levelrail"
	prepare_dev_egress
	start_api
	if [ -z "$(listening "$web_port")" ]; then
		(cd "$repo_root/web" && LOCAL_API_PORT="$api_port" nohup npx vite --host 127.0.0.1 --port "$web_port" >"$dir/vite.log" 2>&1 &)
	fi
	if wait_api; then
		echo "dev-local: up. UI http://127.0.0.1:$web_port  API http://127.0.0.1:$api_port  login dev/dev"
		echo "dev-local: token sign-in for test browsers (never log or share): http://127.0.0.1:$web_port/api/v1/auth/dev-login?token=$(dev_login_token)&next=/"
		return 0
	fi
	echo "dev-local: API did not come up, see $dir/server.log" >&2
	tail -10 "$dir/server.log" >&2
	return 1
}

start() {
	[ -z "$(listening "$api_port")" ] || { echo "dev-local: port $api_port already in use, run restart" >&2; return 1; }
	build_next || return 1
	bring_up
}

# restart builds first, so a failed build never stops the running API.
restart() {
	build_next || return 1
	stop
	bring_up
}

status() {
	echo "api  :$api_port $([ -n "$(listening "$api_port")" ] && echo up || echo down)"
	echo "web  :$web_port $([ -n "$(listening "$web_port")" ] && echo up || echo down)"
}

watch() {
	local interval="${LOCAL_WATCH_INTERVAL:-2}" stamp="$dir/.watch-stamp" changed
	stop
	start || return 1
	touch "$stamp"
	trap 'stop; exit 0' INT TERM
	echo "dev-local: watching Go sources every ${interval}s (web hot-reloads through Vite), Ctrl-C stops both"
	while sleep "$interval"; do
		changed="$(cd "$repo_root" && find cmd internal kit proto -name '*.go' -newer "$stamp" 2>/dev/null | head -1)"
		[ -n "$changed" ] || continue
		# Touch before building so an edit made mid-build triggers another pass.
		touch "$stamp"
		echo "dev-local: $changed changed, rebuilding"
		if build_binary "$dir/levelrail.next"; then
			stop_api
			mv "$dir/levelrail.next" "$dir/levelrail"
			start_api
			wait_api && echo "dev-local: API restarted" || echo "dev-local: API did not come up, see $dir/server.log" >&2
		else
			echo "dev-local: build failed, keeping the running server" >&2
		fi
	done
}

case "${1:-}" in
start) start ;;
stop) stop ;;
restart) restart ;;
status) status ;;
watch) watch ;;
*) echo "usage: $0 start|stop|restart|status|watch" >&2; exit 2 ;;
esac
