#!/usr/bin/env bash
#
# capture-demo.sh: populated hero screenshots from demo mode (see
# docs/screenshots.md). Seeds 14 days of fictional history into a scratch data
# dir, serves it with `levelrail demo serve` (loopback, no Docker), logs in as
# the read-only demo account and shoots the pages in shots-demo.yml, oled,
# -light and -dark. The demo banner, tour and blocked-write toast are hidden per shot.
# Everything lives under a throwaway scratch dir removed on exit.
#
# Requires: Go, sqlite3 (optional, release rows), Node/npm, Python 3 with playwright, and shot-scraper on PATH.
# Env: OUT_DIR (default docs/assets/screenshots), SCALE_FACTOR (device pixel ratio, default 1), NO_OPTIMIZE=1, KEEP_SCRATCH=1, SHOT_WORKERS (parallel
# shot-scraper processes per theme, default 4), ONLY="name1,name2" (output names),
# THEMES="oled,light,dark" (subset, default all three; the manifest picks per shot), ALL_SHOTS=1 (also shots with an empty usedIn), FORCE_BUILD=1 (ignore the build cache), WAIT_FLOOR_MS (default 800),
# SHOTS_FILE (another shot list; the stubbed views are skipped then),
# EXTRA_STORAGE_JSON (localStorage entries, such as appearance settings, to capture with),
# SEED_SQL (a file applied to the scratch demo database after seeding),
# DEMO_URL (shoot an already running demo instance, skips build, seed and serve).
set -uo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
OUT_DIR="${OUT_DIR:-$REPO_ROOT/docs/assets/screenshots}"

SCRATCH_DIR="$(mktemp -d "${TMPDIR:-/tmp}/levelrail-demo-screenshot.XXXXXX")"
BIN="$SCRATCH_DIR/levelrail"
DATA_DIR="$SCRATCH_DIR/data"
SERVER_LOG="$SCRATCH_DIR/server.log"
STORAGE_STATE="$SCRATCH_DIR/storage_state.json"
CAPTURE_START="$(date +%s)"
T_START="$CAPTURE_START"
SHOT_WORKERS="${SHOT_WORKERS:-4}"
# oled has no file suffix, light is -light, dark is -dark (see theme_plan.py; manifest.json picks per shot).
THEMES="${THEMES:-oled,light,dark}"
ONLY="${ONLY:-}"
WAIT_FLOOR_MS="${WAIT_FLOOR_MS:-800}"
CACHE_DIR="${XDG_CACHE_HOME:-$HOME/.cache}/levelrail-screenshots"
mkdir -p "$CACHE_DIR"
mkdir -p "$DATA_DIR" "$OUT_DIR"

SERVER_PID=""

log() { echo "[capture-demo.sh] $*"; }

cleanup() {
  if [ -n "$SERVER_PID" ] && kill -0 "$SERVER_PID" 2>/dev/null; then
    kill "$SERVER_PID" 2>/dev/null
    wait "$SERVER_PID" 2>/dev/null
  fi
  if [ "${KEEP_SCRATCH:-0}" != "1" ]; then
    rm -rf "$SCRATCH_DIR"
  else
    log "KEEP_SCRATCH=1: leaving $SCRATCH_DIR in place"
  fi
}
trap cleanup EXIT

fail() {
  log "ERROR: $*"
  exit 1
}

port_free() {
  ! lsof -i ":$1" >/dev/null 2>&1
}

pick_port() {
  local start="$1" port
  for port in $(seq "$start" $((start + 30))); do
    if port_free "$port"; then
      echo "$port"
      return 0
    fi
  done
  return 1
}

if [ -n "${DEMO_URL:-}" ]; then
  BASE_URL="${DEMO_URL%/}"
  log "using the running demo instance at $BASE_URL"
  curl -s "$BASE_URL/api/v1/demo" | grep -q '"enabled":[[:space:]]*true' || fail "DEMO_URL is not a demo instance"
else
  HTTP_PORT="$(pick_port 8095)" || fail "no free HTTP port found near 8095"
  BASE_URL="http://127.0.0.1:${HTTP_PORT}"
  log "using HTTP port $HTTP_PORT"
fi

export PLAYWRIGHT_BROWSERS_PATH="${PLAYWRIGHT_BROWSERS_PATH:-$HOME/Library/Caches/ms-playwright}"
T_BUILD=0
T_SEED=0

# DEMO_URL skips build, seed and serve, for hosts where demo serve refuses to start.
if [ -z "${DEMO_URL:-}" ]; then

# --- build ----------------------------------------------------------------

# Binary and web/dist live in the cache dir so reruns reuse them. The stamp
# covers HEAD plus uncommitted and untracked changes under the built dirs.
T_BUILD0="$(date +%s)"
CACHED_BIN="$CACHE_DIR/levelrail"
CACHED_DIST="$CACHE_DIR/web-dist"
STAMP_FILE="$CACHE_DIR/build.stamp"
STAMP="$(
  cd "$REPO_ROOT" && {
    git rev-parse HEAD
    git diff HEAD -- web cmd internal
    git ls-files -o --exclude-standard -- web cmd internal | grep -v '^web/dist/' | while read -r f; do echo "$f"; cat "$f"; done
    echo "disk:0.5/0.1"
  } | shasum | cut -d' ' -f1
)"

if [ "${FORCE_BUILD:-0}" != "1" ] && [ -x "$CACHED_BIN" ] && [ "$(cat "$STAMP_FILE" 2>/dev/null)" = "$STAMP" ]; then
  log "build cache hit ($STAMP), skipping web and go build"
  [ -d "$REPO_ROOT/web/dist" ] || { [ -d "$CACHED_DIST" ] && cp -R "$CACHED_DIST" "$REPO_ROOT/web/dist"; }
else
  log "build cache miss, building web frontend (web/dist)"
  # Demo thresholds keep the maintainer's real disk pressure out of the shots.
  (cd "$REPO_ROOT/web" && VITE_DISK_WARN_FREE_PERCENT=0.5 VITE_DISK_CRITICAL_FREE_PERCENT=0.1 npm run build >/dev/null) || fail "web build failed"

  log "building control plane binary"
  (cd "$REPO_ROOT" && go build -tags embedweb -o "$CACHED_BIN.tmp" ./cmd/levelrail) || fail "control plane build failed"
  mv "$CACHED_BIN.tmp" "$CACHED_BIN"
  rm -rf "$CACHED_DIST"
  cp -R "$REPO_ROOT/web/dist" "$CACHED_DIST" || log "could not cache web/dist"
  echo "$STAMP" >"$STAMP_FILE"
fi
cp "$CACHED_BIN" "$BIN"
T_BUILD="$(( $(date +%s) - T_BUILD0 ))"

# --- seed and serve -----------------------------------------------------------

T_SEED0="$(date +%s)"
log "seeding demo data"
APP_BRAND_FILE="$REPO_ROOT/brand.yaml" APP_DATA_DIR="$DATA_DIR" "$BIN" demo seed --seed 1 --scenario "${SCENARIO:-calm}" >"$SCRATCH_DIR/seed.log" 2>&1 \
  || { cat "$SCRATCH_DIR/seed.log"; fail "demo seed failed"; }

# Release rows for the app overview Releases card (best effort).
if command -v sqlite3 >/dev/null 2>&1; then
  sqlite3 "$DATA_DIR/levelrail.db" <"$SCRIPT_DIR/demo-extra-seed.sql" || log "extra seed failed, release shots will be empty"
else
  log "sqlite3 not found, skipping extra release seed"
fi

# Settled, full estate for the hero shots (marketing rows, then fictional polish).
if command -v sqlite3 >/dev/null 2>&1 && [ "${DEMO_POLISH:-1}" = "1" ]; then
  sqlite3 "$DATA_DIR/levelrail.db" <"$SCRIPT_DIR/demo-showcase-seed.sql" || log "showcase seed failed"
  python3 "$SCRIPT_DIR/demo-polish.py" "$DATA_DIR" || log "demo polish failed, shots may show empty or warning states"
fi

if [ -n "${SEED_SQL:-}" ]; then
  sqlite3 "$DATA_DIR/levelrail.db" <"$SEED_SQL" || fail "SEED_SQL failed"
fi

# demo serve refuses to start when any of the unset variables is present.
env -u DOCKER_HOST -u APP_AGENT_ADDR -u APP_INGRESS_HTTP_ADDR -u APP_INGRESS_HTTPS_ADDR \
  APP_BRAND_FILE="$REPO_ROOT/brand.yaml" \
  APP_DEMO_MODE=1 \
  APP_RELEASE_BINDINGS=shadow \
  APP_ANALYSIS_ENABLED=on \
  APP_STATUS_PAGE_SAMPLE_INTERVAL=2s \
  APP_DATA_DIR="$DATA_DIR" \
  APP_HTTP_ADDR="127.0.0.1:${HTTP_PORT}" \
  "$BIN" demo serve >"$SERVER_LOG" 2>&1 &
SERVER_PID=$!
log "demo server starting (pid $SERVER_PID), log at $SERVER_LOG"

i=0
until curl -s "$BASE_URL/api/v1/demo" | grep -q '"enabled":[[:space:]]*true'; do
  i=$((i + 1))
  if [ "$i" -ge 30 ]; then
    tail -40 "$SERVER_LOG"
    fail "demo server did not become ready within 30s"
  fi
  kill -0 "$SERVER_PID" 2>/dev/null || { tail -40 "$SERVER_LOG"; fail "demo server exited early"; }
  sleep 1
done
log "demo server ready"
T_SEED="$(( $(date +%s) - T_SEED0 ))"

fi

# --- login ----------------------------------------------------------------------

log "logging in as the read-only demo account"
LEVELRAIL_URL="$BASE_URL" LEVELRAIL_USER=demo LEVELRAIL_PASS=demo-readonly \
  python3 "$SCRIPT_DIR/login_state.py" "$STORAGE_STATE" || fail "browser login failed"

# --- storage states: theme + tour dismissed ---------------------------------------
#
# demo.tour.dismissed.v1 is the key web/src/lib/demoTour.ts reads; the theme
# is pinned through levelrail-theme (ThemeProvider.tsx).
STATE_DARK="$SCRATCH_DIR/storage_state_dark.json"
STATE_LIGHT="$SCRATCH_DIR/storage_state_light.json"
STATE_OLED="$SCRATCH_DIR/storage_state_oled.json"
python3 - "$STORAGE_STATE" "$STATE_DARK" "$STATE_LIGHT" "$STATE_OLED" "$BASE_URL" <<'PY' || fail "could not write storage states"
import json, os, sys
src, dark, light, oled, origin = sys.argv[1:6]
base = json.load(open(src))
stored = {"shell.mode.dismissed": "1", "levelrail.recovery.nudge.snoozedUntil.v1": "4102444800000", "apps.viewMode.v1": "table", **json.loads(os.environ.get("EXTRA_STORAGE_JSON") or "{}")}
managed = {"levelrail-theme", "demo.tour.dismissed.v1", *stored}
for path, theme in ((dark, "dark"), (light, "light"), (oled, "oled")):
    state = dict(base)
    origins = []
    found = False
    extra = [{"name": "levelrail-theme", "value": theme}, {"name": "demo.tour.dismissed.v1", "value": "1"}]
    extra += [{"name": k, "value": v} for k, v in stored.items()]
    for o in base.get("origins", []):
        if o.get("origin") != origin:
            origins.append(o)
            continue
        found = True
        items = [i for i in o.get("localStorage", []) if i.get("name") not in managed]
        origins.append({**o, "localStorage": items + extra})
    if not found:
        origins.append({"origin": origin, "localStorage": extra})
    state["origins"] = origins
    json.dump(state, open(path, "w"))
PY

# --- capture ------------------------------------------------------------------------
#
# The banner is a role=status strip; the blocked-write toast lives in the
# toast portal; the floating help bubble is the small fixed element in the
# bottom-right corner. All are hidden with display:none so React keeps its nodes.
CHROME_JS="(() => { const s = document.createElement('style'); s.textContent = '[data-slot=toast-portal],[data-slot=toast-viewport],[aria-label^=Get][class*=fixed],[aria-label*=dock][class*=fixed]{display:none !important}'; document.head.appendChild(s); document.querySelectorAll('section,div').forEach(e => { if (e.children.length < 12 && /Could you recover today/.test(e.textContent || '') && e.getBoundingClientRect().height < 260) e.style.display = 'none'; }); document.querySelectorAll('[data-state=none]').forEach(e => { if (e.parentElement && /command line/i.test(e.parentElement.getAttribute('aria-label') || '')) e.style.display = 'none'; }); document.querySelectorAll('[role=status]').forEach(e => { if (/read-only demo|live demo, fictional data/i.test(e.textContent || '')) e.style.display = 'none'; }); document.querySelectorAll('button,a,div').forEach(e => { const r = e.getBoundingClientRect(); if (getComputedStyle(e).position === 'fixed' && r.width < 90 && r.height < 90 && r.right > innerWidth - 100 && r.bottom > innerHeight - 100) e.style.display = 'none'; }); })()"

# Escape the sed replacement metacharacters that appear in the snippet.
CHROME_JS_SED="${CHROME_JS//\\/\\\\}"
CHROME_JS_SED="${CHROME_JS_SED//&/\\&}"
CHROME_JS_SED="${CHROME_JS_SED//#/\\#}"

BASE_CFG="$SCRATCH_DIR/shots.base.yml"
sed -e "s#__BASE_URL__#${BASE_URL}#g" -e "s#__OUT_DIR__#${OUT_DIR}#g" -e "s#__CHROME_JS__#${CHROME_JS_SED}#g" \
  "${SHOTS_FILE:-$SCRIPT_DIR/shots-demo.yml}" >"$BASE_CFG"

# Page-ready condition: main mounted and no loading skeleton or busy region left.
WAIT_FOR_JS="document.querySelector('main') !== null && !document.querySelector('[aria-busy=true], [data-slot=skeleton], .animate-pulse.bg-muted')"

T_CAP0="$(date +%s)"
# stub_shots.py owns the views the demo account cannot read; the rest go to shot-scraper.
STUB_NAMES=" $(python3 "$SCRIPT_DIR/stub_shots.py" names) "
PAGE_ONLY=""
for n in ${ONLY//,/ }; do
  case "$STUB_NAMES" in
    *" $n "*) ;;
    *) PAGE_ONLY="${PAGE_ONLY:+$PAGE_ONLY,}$n" ;;
  esac
done
CHUNKS=""
if [ -z "$ONLY" ] || [ -n "$PAGE_ONLY" ]; then
  CHUNKS="$(python3 "$SCRIPT_DIR/shard.py" "$BASE_CFG" "$SCRATCH_DIR/shots" "$SHOT_WORKERS" "$PAGE_ONLY" "$WAIT_FLOOR_MS" "$WAIT_FOR_JS" "$THEMES")" \
    || fail "could not build shot chunks (check ONLY and THEMES)"
fi
CAPTURE_START="$(date +%s)"

PIDS=()
NAMES=()
for cfg in $CHUNKS; do
  name="$(basename "$cfg" .yml)"
  theme="$(echo "$name" | cut -d. -f2)"
  state="$STATE_DARK"
  [ "$theme" = "light" ] && state="$STATE_LIGHT"
  [ "$theme" = "oled" ] && state="$STATE_OLED"
  (cd "$REPO_ROOT" && shot-scraper multi "$cfg" --auth "$state" --timeout 90000 --scale-factor "${SCALE_FACTOR:-1}") >"$SCRATCH_DIR/$name.log" 2>&1 &
  PIDS+=($!)
  NAMES+=("$name")
done
log "capturing ${#PIDS[@]} chunks in parallel (themes: $THEMES, workers per theme: $SHOT_WORKERS)"

failed=0
for ((idx = 0; idx < ${#PIDS[@]}; idx++)); do
  if ! wait "${PIDS[$idx]}"; then
    failed=1
    log "chunk ${NAMES[$idx]} failed:"
    tail -20 "$SCRATCH_DIR/${NAMES[$idx]}.log"
  fi
done
[ "$failed" = "0" ] || fail "shot-scraper run failed"
[ -n "${SHOTS_FILE:-}" ] || python3 "$SCRIPT_DIR/stub_shots.py" run "$BASE_URL" "$OUT_DIR" "$CHROME_JS" "$WAIT_FOR_JS" "$THEMES" "$ONLY" "$STATE_DARK" "$STATE_LIGHT" "$STATE_OLED" \
  || fail "stubbed shot run failed"
T_CAP="$(( $(date +%s) - T_CAP0 ))"

# --- optimize ---------------------------------------------------------------------------
T_OPT0="$(date +%s)"
if [ "${NO_OPTIMIZE:-0}" = "1" ]; then log "optimizer skipped (NO_OPTIMIZE=1)"; else python3 "$SCRIPT_DIR/optimize.py" "$OUT_DIR" "$CAPTURE_START" || log "optimizer step skipped (Pillow unavailable)"; fi
T_OPT="$(( $(date +%s) - T_OPT0 ))"

log "done: screenshots written to $OUT_DIR (oled, -light and -dark)"
log "timing (s): build=$T_BUILD seed=$T_SEED capture=$T_CAP optimize=$T_OPT total=$(( $(date +%s) - T_START ))"
