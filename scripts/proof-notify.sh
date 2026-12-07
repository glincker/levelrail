#!/usr/bin/env bash
# Real-host proof: ntfy, Discord, Slack and Telegram channels sent through the
# product: test send, one alert rule firing and resolving, one failed deploy.
# Only the channels, rules, targets and app it creates are removed on exit.
#
# Required env:
#   LEVELRAIL_API_URL   HTTPS dashboard address of the host under test
#   LEVELRAIL_TOKEN     API token with root access (short lived)
#   PROOF_SSH           ssh target of the host, used only to read the journal
# Optional env:
#   PROOF_NOTIFY_ENV    file (mode 600) setting DISCORD_WEBHOOK_URL, SLACK_WEBHOOK_URL,
#                       TELEGRAM_BOT_TOKEN, TELEGRAM_CHAT_ID, NTFY_TOPIC_URL
#   PROOF_KINDS         default "ntfy discord slack telegram"; each must be configured
#                       (ntfy defaults to a random topic on ntfy.sh)
#   PROOF_UNIT          systemd unit of the control plane (default levelrail)
#   PROOF_CLI           CLI binary (default levelrail-cli)
#   PROOF_BASE_IMAGE    image of the throwaway app (default nginx:alpine)
#   PROOF_BAD_URL       address that must fail (default https://proof.invalid/hook)
#   PROOF_WAIT_SECONDS  wait for each stage (default 240)
set -euo pipefail

PROOF_NAME=proof-notify
. "$(dirname "$0")/proof-lib.sh"
need_cli
need_ssh "the journal secret check needs it"
KINDS="${PROOF_KINDS:-ntfy discord slack telegram}"
UNIT="${PROOF_UNIT:-levelrail}"
BASE_IMAGE="${PROOF_BASE_IMAGE:-nginx:alpine}"
BAD_URL="${PROOF_BAD_URL:-https://proof.invalid/hook}"
APP="proof-notify-$RUN"
if [ -n "${PROOF_NOTIFY_ENV:-}" ]; then
  # shellcheck disable=SC1090
  . "$PROOF_NOTIFY_ENV"
fi
NTFY_TOPIC_URL="${NTFY_TOPIC_URL:-https://ntfy.sh/proof-$(od -An -N12 -tx1 /dev/urandom | tr -d ' \n')}"
CHANNELS=()
RULES=()
TARGETS=()

cleanup() {
  local id
  for id in ${TARGETS[@]+"${TARGETS[@]}"}; do api DELETE "/api/v1/apps/$APP/deploy-notify-targets/$id"; done
  for id in ${RULES[@]+"${RULES[@]}"}; do api DELETE "/api/v1/apps/$APP/alerts/$id"; done
  delete_created_apps
  for id in ${CHANNELS[@]+"${CHANNELS[@]}"}; do api DELETE "/api/v1/notification-channels/$id"; done
}

# kind_url KIND: the destination, plus its secret part in the journal pattern list.
kind_url() {
  case "$1" in
    ntfy) url="$NTFY_TOPIC_URL"; secret="${url##*/}" ;;
    discord) url="${DISCORD_WEBHOOK_URL:?set DISCORD_WEBHOOK_URL}"; secret="${url##*/}" ;;
    slack) url="${SLACK_WEBHOOK_URL:?set SLACK_WEBHOOK_URL}"; secret="${url##*/}" ;;
    telegram)
      secret="${TELEGRAM_BOT_TOKEN:?set TELEGRAM_BOT_TOKEN}"
      url="https://api.telegram.org/bot$secret/sendMessage?chat_id=${TELEGRAM_CHAT_ID:?set TELEGRAM_CHAT_ID}"
      ;;
    *) die "unknown kind $1" ;;
  esac
  printf '%s\n' "$secret" >>"$WORK/secrets"
}

# add_channel NAME KIND URL: created over the API so the destination stays off command lines.
add_channel() {
  (umask 077; P_NAME="$1" P_KIND="$2" P_URL="$3" jq -n '{name: env.P_NAME, kind: env.P_KIND, notify_url: env.P_URL, enabled: true}' >"$WORK/channel.json")
  api POST /api/v1/notification-channels "@$WORK/channel.json"
  rm -f "$WORK/channel.json"
  [ "$CODE" = 200 ] || [ "$CODE" = 201 ] || die "create $2 channel: HTTP $CODE"
  channel_id="$(jq -r .id "$WORK/body")"
  CHANNELS+=("$channel_id")
}

# delivered ID TRIGGER true|false: a delivery row with that outcome exists.
delivered() {
  api GET "/api/v1/notification-channels/$1/deliveries?limit=100"
  [ "$CODE" = 200 ] && jq -e --arg t "$2" --argjson ok "$3" '[.. | objects | select(.trigger? == $t and .success == $ok)] | length > 0' "$WORK/body" >/dev/null
}
expect_row() {
  if wait_for "$WAIT" delivered "$2" "$3" "$4"; then pass "$1: $3 row, success=$4"; else fail "$1: no $3 row with success=$4"; fi
}

rule_json() {
  jq -n --arg n "$1" --arg c "$2" --argjson t "$3" '{name: $n, kind: "threshold", metric: "memory_usage_bytes", comparator: ">", threshold: $t, channel_id: $c, enabled: true}'
}

: >"$WORK/secrets"
since="$(host_ssh date +%s)"
create_app "$APP" "{\"name\":\"$APP\",\"image\":\"$BASE_IMAGE\",\"port\":80}"

ids=()
names=()
for kind in $KINDS; do
  kind_url "$kind"
  add_channel "proof-notify-$kind-$RUN" "$kind" "$url"
  ids+=("$channel_id")
  names+=("$kind")
  if cli channels test "$channel_id" >"$WORK/cli.log" 2>&1; then pass "$kind: channels test accepted"; else fail "$kind: channels test failed"; fi
  expect_row "$kind" "$channel_id" test true
done

# Alert rule fires on any memory use, then resolves once the threshold is out of reach.
for i in "${!ids[@]}"; do
  api POST "/api/v1/apps/$APP/alerts" "$(rule_json "proof-rule-${names[$i]}-$RUN" "${ids[$i]}" 1)"
  want "create ${names[$i]} rule" 200 201
  RULES+=("$(jq -r .id "$WORK/body")")
done
for i in "${!ids[@]}"; do expect_row "${names[$i]}" "${ids[$i]}" alert-fired true; done
for i in "${!ids[@]}"; do
  api PUT "/api/v1/apps/$APP/alerts/${RULES[$i]}" "$(rule_json "proof-rule-${names[$i]}-$RUN" "${ids[$i]}" 1000000000000000)"
  want "raise ${names[$i]} threshold" 200
done
for i in "${!ids[@]}"; do expect_row "${names[$i]}" "${ids[$i]}" alert-resolved true; done

# A build from an unreachable repository is a failed deploy that serves nothing new.
for i in "${!ids[@]}"; do
  api POST "/api/v1/apps/$APP/deploy-notify-targets" "{\"channel_id\":\"${ids[$i]}\",\"enabled\":true}"
  want "attach ${names[$i]} to deploys" 200 201
  TARGETS+=("$(jq -r .id "$WORK/body")")
done
api POST "/api/v1/apps/$APP/builds" '{"repo_url":"https://proof.invalid/none.git","ref":"main","build":{"type":"dockerfile"}}'
want "trigger failing build" 200 201 202
for i in "${!ids[@]}"; do expect_row "${names[$i]}" "${ids[$i]}" deploy-failed true; done

case " $KINDS " in
  *" ntfy "*)
    seen() { curl -sS -m 20 "$NTFY_TOPIC_URL/json?poll=1" 2>/dev/null | grep -q "proof-rule-ntfy-$RUN"; }
    if wait_for 60 seen; then pass "ntfy topic returns the run marker"; else fail "ntfy topic poll has no run marker"; fi
    ;;
esac

add_channel "proof-notify-bad-$RUN" generic "$BAD_URL"
cli channels test "$channel_id" >"$WORK/cli.log" 2>&1 && fail "a wrong URL was reported as sent"
expect_row "wrong URL" "$channel_id" test false

# Secrets must be masked on read and absent from the journal. Patterns stay on this machine.
api GET /api/v1/notification-channels
want "list channels" 200
if grep -qF -f "$WORK/secrets" "$WORK/body"; then fail "channel list shows a secret"; else pass "channel list masks every destination"; fi
host_ssh "journalctl -u '$UNIT' --since @$since --no-pager" >"$WORK/journal" || die "read journal"
[ -s "$WORK/journal" ] || die "journal is empty, check PROOF_UNIT"
hits="$(grep -cF -f "$WORK/secrets" "$WORK/journal" || true)"
if [ "$hits" = 0 ]; then pass "journal has 0 lines with a webhook path or bot token"; else fail "journal has $hits lines with a secret"; fi
log "now check the chat rooms for the messages tagged $RUN"
exit "$FAIL"
