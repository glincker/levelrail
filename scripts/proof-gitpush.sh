#!/usr/bin/env bash
# Real-host proof: git push deploy with a real BuildKit build, served on an
# sslip.io host with a real certificate, then the refusal and cleanup edges. The
# throwaway app and its remote are removed on exit and the beta switch is put back.
#
# Required env:
#   LEVELRAIL_API_URL   HTTPS dashboard address of the host under test
#   LEVELRAIL_TOKEN     API token with root access (short lived)
# Optional env:
#   PROOF_APP           throwaway app name, must not exist yet
#   PROOF_BASE_IMAGE    image the empty app is created from (default nginx:alpine)
#   PROOF_WAIT_SECONDS  wait for each stage (default 240)
set -euo pipefail

PROOF_NAME=proof-gitpush
. "$(dirname "$0")/proof-lib.sh"
command -v git >/dev/null || die "git is required"
APP="${PROOF_APP:-proof-gitpush-$RUN}"
BASE_IMAGE="${PROOF_BASE_IMAGE:-nginx:alpine}"
MARK="gitpush-proof-$RUN"
FEATURE_WAS=""
host=""

# purge_deleted_app: frees the name a delete holds for the undo window (root token).
purge_deleted_app() {
  api DELETE "/api/v1/recently-deleted/app/$APP" "{\"confirm\":\"$APP\"}"
  case "$CODE" in 2* | 404) ;; *) die "purge deleted app $APP: HTTP $CODE $(brief)" ;; esac
}

cleanup() {
  if [ "${#CREATED_APPS[@]}" -gt 0 ]; then
    api DELETE "/api/v1/apps/$APP/git-remote"
    delete_created_apps
    api DELETE "/api/v1/recently-deleted/app/$APP" "{\"confirm\":\"$APP\"}"
  fi
  if [ "$FEATURE_WAS" = "false" ]; then
    api PUT /api/v1/settings/beta-features/git-push '{"enabled":false}'
  fi
}

# issue_remote: sets token, url and branch without printing the token.
issue_remote() {
  api POST "/api/v1/apps/$APP/git-remote"
  [ "$CODE" = 200 ] || die "issue remote: HTTP $CODE"
  token="$(jq -r .token "$WORK/body")"
  url="$(jq -r .url "$WORK/body")"
  branch="$(jq -r .branch "$WORK/body")"
  : >"$WORK/body"
}

# push TOKEN REFSPEC: output goes to push.log, printed redacted.
push() {
  local rc=0
  GIT_TERMINAL_PROMPT=0 LEVELRAIL_GIT_TOKEN="$1" git \
    -c credential.helper= \
    -c 'credential.helper=!f() { echo username=git; echo "password=$LEVELRAIL_GIT_TOKEN"; }; f' \
    push "$url" "$2" >"$WORK/push.log" 2>&1 || rc=$?
  sed -E 's/gp_[A-Za-z0-9_-]+/gp_REDACTED/g' "$WORK/push.log" | tail -n 8
  return "$rc"
}

commit_all() {
  git add -A
  git -c user.name=proof -c user.email=proof@example.invalid commit -q -m "$1"
}

new_repo() {
  mkdir "$WORK/$1"
  cd "$WORK/$1"
  git init -q -b "$branch"
  printf 'FROM %s\nCOPY index.html /usr/share/nginx/html/index.html\n' "$BASE_IMAGE" >Dockerfile
  printf '%s\n' "$2" >index.html
  commit_all "$1"
}

serves() { grep -q "$1" <<<"$(curl -sS -m 10 "https://$host/" 2>/dev/null || true)"; }

# refused LABEL PATTERN TOKEN REFSPEC: the push must fail, say why, and leave the old page up.
refused() {
  if push "$3" "$4"; then
    fail "$1: the push was accepted"
  elif ! grep -qiE "$2" "$WORK/push.log"; then
    fail "$1: refused without the expected reason ($2)"
  elif ! serves "$MARK"; then
    fail "$1: the previous page is no longer served"
  else
    pass "$1 refused, previous page still served"
  fi
}

# 1. Switch git-push on when it is off, remember the old state.
api GET /api/v1/settings/beta-features
want "read beta switches" 200
state="$(jq -r '.[] | select(.id=="git-push") | .enabled' "$WORK/body")"
FEATURE_WAS="$state"
if [ "$state" != "true" ]; then
  api PUT /api/v1/settings/beta-features/git-push '{"enabled":true}'
  want "enable git-push" 200
fi
log "git-push was enabled=$state"

# 2. Throwaway app from a base image, so the push is what changes it.
app_json="{\"name\":\"$APP\",\"image\":\"$BASE_IMAGE\",\"port\":80}"
create_app "$APP" "$app_json"
pass "app $APP created"
got_host() { host="$(auto_host "$APP")"; [ -n "$host" ]; }
wait_for 60 got_host || die "no automatic hostname for $APP"
log "hostname $host"

# 3. Issue the remote.
issue_remote
pass "remote issued, url $url, deploy branch $branch"

# 4. Push a tiny repo with a Dockerfile that copies a marker page.
new_repo repo "$MARK"
commit="$(git rev-parse --short HEAD)"
started=$SECONDS
if push "$token" "HEAD:refs/heads/$branch" && grep -q "Deploy succeeded" "$WORK/push.log"; then
  pass "push and deploy succeeded in $((SECONDS - started))s (commit $commit)"
else
  die "push failed"
fi

# 5. Serve check on the real hostname with certificate verification on.
wait_for "$WAIT" serves "$MARK" || die "marker not served on https://$host/"
pass "https://$host/ serves the pushed build"
verify="$(curl -sS -m 10 -o /dev/null -w '%{ssl_verify_result} %{http_code}' "https://$host/")"
if [ "$verify" = "0 200" ]; then pass "certificate verifies, HTTP 200"; else fail "tls/http result $verify"; fi

# 6. The deploy is in history with the commit.
api GET "/api/v1/apps/$APP/deploy-attempts"
want "deploy history" 200
if grep -q "$commit" "$WORK/body"; then pass "deploy history names commit $commit"; else fail "commit $commit missing from deploy history"; fi

# 7. Refusals: none of these may change what is served.
printf 'second %s\n' "$RUN" >index.html
commit_all second
refused "wrong token" 'auth|401|403|denied' "gp_wrong$RUN" "HEAD:refs/heads/$branch"
refused "wrong branch" 'deploys' "$token" "HEAD:refs/heads/proof-other"
printf 'FROM %s\nRUN false\n' "$BASE_IMAGE" >Dockerfile
commit_all broken
refused "broken Dockerfile" 'Deploy failed' "$token" "HEAD:refs/heads/$branch"
git reset -q --hard HEAD~1
api PUT "/api/v1/apps/$APP/deploy-freeze" '{"windows":[{"cron":"* * * * *","duration":"10m","reason":"proof freeze"}]}'
want "set deploy freeze" 200
refused "push during a freeze" 'freeze|frozen' "$token" "HEAD:refs/heads/$branch"
api PUT "/api/v1/apps/$APP/deploy-freeze" '{"windows":[]}'
want "clear deploy freeze" 200

# 8. Delete leaves no retained copy app and no stored push copy.
api DELETE "/api/v1/apps/$APP/git-remote"
want "revoke remote" 200 204
api DELETE "/api/v1/apps/$APP"
want "delete app" 200 202 204
CREATED_APPS=()
no_siblings() {
  api GET /api/v1/apps
  [ "$CODE" = 200 ] && jq -e --arg n "$APP" '[.[] | select(.name == $n or (.name | startswith($n + "-dep")))] | length == 0' "$WORK/body" >/dev/null
}
if wait_for 60 no_siblings; then
  pass "delete left no app and no -dep copy"
else
  fail "delete left: $(jq -r --arg n "$APP" '.[] | select(.name | startswith($n)) | .name' "$WORK/body" | tr '\n' ' ')"
  CREATED_APPS=("$APP")
  exit 1
fi

# 9. The recreated name accepts an unrelated history without a force push.
# The delete holds the name for the undo window, so end the window first.
purge_deleted_app
create_app "$APP" "$app_json"
issue_remote
new_repo fresh "fresh-$RUN"
if push "$token" "HEAD:refs/heads/$branch" && grep -q "Deploy succeeded" "$WORK/push.log"; then
  pass "recreated app accepts a new history, no stored copy survived"
else
  fail "recreated app refused a new history"
fi
exit "$FAIL"
