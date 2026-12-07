#!/usr/bin/env bash
# Real-host proof: resource advisor suggest and manual apply. Advice needs a day
# of history, so run it twice: PROOF_PHASE=prepare creates a throwaway app and
# leaves it running, PROOF_PHASE=verify (24h later) applies one suggestion to
# that app only, then deletes it. No other container's limit may change.
#
# Required env:
#   LEVELRAIL_API_URL   HTTPS dashboard address of the host under test
#   LEVELRAIL_TOKEN     API token with root access (short lived)
#   PROOF_PHASE         prepare or verify
# Required for verify:
#   PROOF_ADVISOR_APP   the app name printed by prepare (starts with proof-advisor-)
#   PROOF_SSH           ssh target of the host: docker inspect and the journal
#   PROOF_READ_TOKEN    API token with only the read ability
# Optional env:
#   PROOF_KEEP=1        keep the app after verify, to run it again
#   PROOF_UNIT          systemd unit of the control plane (default levelrail)
#   PROOF_CLI           CLI binary (default levelrail-cli)
#   PROOF_BASE_IMAGE    default nginx:alpine
set -euo pipefail

PROOF_NAME=proof-advisor
. "$(dirname "$0")/proof-lib.sh"
PHASE="${PROOF_PHASE:?set PROOF_PHASE to prepare or verify}"
UNIT="${PROOF_UNIT:-levelrail}"
FEATURE_WAS=""
APP=""

cleanup() {
  if [ "$FEATURE_WAS" = false ]; then api PUT /api/v1/settings/beta-features/resource-advisor '{"enabled":false}'; fi
  if [ "$PHASE" = prepare ]; then
    [ "$FAIL" = 0 ] || delete_created_apps
  elif [ -n "$APP" ]; then
    if [ "${PROOF_KEEP:-}" = 1 ]; then log "keeping $APP"; else delete_app "$APP"; fi
  fi
}

if [ "$PHASE" = prepare ]; then
  name="proof-advisor-$RUN"
  create_app "$name" "{\"name\":\"$name\",\"image\":\"${PROOF_BASE_IMAGE:-nginx:alpine}\",\"port\":80}"
  pass "created $name and left it running"
  log "after 24h run: PROOF_PHASE=verify PROOF_ADVISOR_APP=$name"
  exit 0
fi
[ "$PHASE" = verify ] || die "PROOF_PHASE must be prepare or verify"

need_cli
need_ssh "limits are read from the engine"
: "${PROOF_READ_TOKEN:?set PROOF_READ_TOKEN}"
name="${PROOF_ADVISOR_APP:?set PROOF_ADVISOR_APP}"
case "$name" in proof-advisor-*) ;; *) die "PROOF_ADVISOR_APP must be an app created by prepare (proof-advisor-...)" ;; esac
api GET "/api/v1/apps/$name"
want "find $name" 200
original="$(jq -c '.resources // null' "$WORK/body")"
APP="$name"

api GET /api/v1/settings/beta-features
want "read beta switches" 200
state="$(jq -r '.[] | select(.id=="resource-advisor") | .enabled' "$WORK/body")"
FEATURE_WAS="$state"
if [ "$state" != true ]; then
  api PUT /api/v1/settings/beta-features/resource-advisor '{"enabled":true}'
  want "enable resource-advisor" 200
fi

# limits: "name memory nanocpus" for every container, own: the throwaway app's.
limits() { host_ssh "docker ps -q | xargs -r docker inspect -f '{{.Name}} {{.HostConfig.Memory}} {{.HostConfig.NanoCpus}}'" | sort; }
own_memory() { limits | awk -v a="$APP" 'index($1, a) {print $2; exit}'; }
others() { limits | awk -v a="$APP" '!index($1, a)'; }

since="$(host_ssh date +%s)"
others >"$WORK/others.before"
cli advisor findings --json >"$WORK/findings.json" 2>"$WORK/cli.log" || die "advisor findings: $(tail -n 3 "$WORK/cli.log")"
if jq -e '[.. | objects | select((.evidence?.window_seconds? // 0) >= 86400)] | length > 0' "$WORK/findings.json" >/dev/null; then
  pass "at least one finding carries 24h or more of evidence"
else
  fail "no finding with 24h of evidence"
fi
id="$(jq -r --arg a "$APP" '[.. | objects | select(.resource?.name? == $a and .action?.type? == "set_memory_limit")][0].id // empty' "$WORK/findings.json")"
[ -n "$id" ] || die "no memory limit suggestion for $APP yet"

before="$(own_memory)"
[ -n "$before" ] || die "no running container found for $APP"
(umask 077; printf 'Authorization: Bearer %s\n' "$PROOF_READ_TOKEN" >"$WORK/read-auth")
API_AUTH="$WORK/read-auth" api POST "/api/v1/resource-advisor/findings/$id/apply" '{"confirm":true}'
if [ "$CODE" = 403 ]; then pass "read only token gets 403"; else fail "read only token got HTTP $CODE"; fi
[ "$(own_memory)" = "$before" ] || fail "the read only call changed the limit"

cli advisor apply "$id" --json >"$WORK/preview.json" 2>"$WORK/cli.log" || die "preview: $(tail -n 3 "$WORK/cli.log")"
want_bytes="$(jq -r .after.memory_bytes "$WORK/preview.json")"
if [ "$(own_memory)" = "$before" ]; then pass "preview without --yes leaves the limit at $before"; else fail "preview changed the limit"; fi
cli advisor apply "$id" --yes >"$WORK/cli.log" 2>&1 || die "apply: $(tail -n 3 "$WORK/cli.log")"
applied() { [ "$(own_memory)" = "$want_bytes" ]; }
if wait_for 60 applied; then pass "engine limit equals the previewed $want_bytes bytes"; else fail "engine limit is $(own_memory), previewed $want_bytes"; fi

api GET "/api/v1/apps/$APP"
want "read $APP" 200
jq -c --argjson r "$original" '.resources = $r' "$WORK/body" >"$WORK/restore.json"
api PUT "/api/v1/apps/$APP" "@$WORK/restore.json"
want "restore limit" 200
restored() { [ "$(own_memory)" = "$before" ]; }
if wait_for 120 restored; then pass "original limit restored"; else fail "limit is $(own_memory), originally $before"; fi

others >"$WORK/others.after"
if diff "$WORK/others.before" "$WORK/others.after"; then pass "limits of every other container unchanged"; else fail "another container changed (see diff)"; fi
api GET /api/v1/settings/runtime/advisor.auto_apply
if [ "$CODE" = 200 ] && jq -e '.value | tostring == "false"' "$WORK/body" >/dev/null; then pass "auto apply is still off"; else fail "advisor.auto_apply: HTTP $CODE $(brief)"; fi
host_ssh "journalctl -u '$UNIT' --since @$since --no-pager" >"$WORK/journal" || die "read journal"
[ -s "$WORK/journal" ] || die "journal is empty, check PROOF_UNIT"
if grep -q "background refresh failed" "$WORK/journal"; then fail "journal reports a failed advisor refresh"; else pass "no failed advisor refresh in the journal"; fi
exit "$FAIL"
