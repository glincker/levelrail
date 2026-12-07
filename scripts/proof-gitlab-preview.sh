#!/usr/bin/env bash
# Real-forge proof: GitLab merge request previews. Creates a private GitLab
# project and a throwaway app, drives open, approve, unapprove, title and label
# edits, a new commit and a merge, then removes the app, previews and project.
#
# Required env:
#   LEVELRAIL_API_URL        public HTTPS address of the host under test (GitLab calls it)
#   LEVELRAIL_TOKEN          API token with root access (short lived)
#   PROOF_GITLAB_TOKEN_FILE  file holding only a GitLab token with api access
# Optional env:
#   PROOF_GITLAB_APPROVER_TOKEN_FILE  second user's token, if authors cannot approve
#   PROOF_GITLAB_URL         default https://gitlab.com
#   PROOF_SSH                ssh target of the host, to check no preview container is left
#   PROOF_BASE_IMAGE         default nginx:alpine
#   PROOF_WAIT_SECONDS       wait for each stage (default 240)
set -euo pipefail

PROOF_NAME=proof-gitlab
. "$(dirname "$0")/proof-lib.sh"
: "${PROOF_GITLAB_TOKEN_FILE:?set PROOF_GITLAB_TOKEN_FILE}"
[ -s "$PROOF_GITLAB_TOKEN_FILE" ] || die "token file is empty or missing"
GITLAB="${PROOF_GITLAB_URL:-https://gitlab.com}"
BASE_IMAGE="${PROOF_BASE_IMAGE:-nginx:alpine}"
APP="proof-glp-$RUN"
BRANCH="proof-feature"
PROJECT=""
MR=""

gl_header() { (umask 077; printf 'PRIVATE-TOKEN: %s\n' "$(tr -d ' \r\n' <"$1")" >"$2"); }
gl_header "$PROOF_GITLAB_TOKEN_FILE" "$WORK/gl-auth"
gl_header "${PROOF_GITLAB_APPROVER_TOKEN_FILE:-$PROOF_GITLAB_TOKEN_FILE}" "$WORK/gl-approver"

# gl METHOD PATH [JSON|@FILE]: like api, against GitLab.
gl() { API="$GITLAB/api/v4" API_AUTH="${GL_AUTH:-$WORK/gl-auth}" api "$@"; }

cleanup() {
  local p
  if [ "${#CREATED_APPS[@]}" -gt 0 ]; then
    if [ -n "$MR" ]; then api POST "/api/v1/apps/$APP/previews/$MR/teardown"; fi
    api GET "/api/v1/apps"
    if [ "$CODE" = 200 ]; then
      for p in $(jq -r --arg p "$APP-pr-" '.[] | select(.name | startswith($p)) | .name' "$WORK/body"); do delete_app "$p"; done
    fi
    api DELETE "/api/v1/apps/$APP/git-source"
    delete_created_apps
  fi
  if [ -n "$PROJECT" ]; then
    gl DELETE "/projects/$PROJECT"
    case "$CODE" in 2*) log "GitLab project $PROJECT scheduled for deletion" ;; *) log "WARNING: delete GitLab project $PROJECT by hand (HTTP $CODE)" ;; esac
  fi
  log "rotate the GitLab token when the run is finished"
}

# commit BRANCH START ACTION MARKER
commit() {
  local json
  json="$(jq -n --arg b "$1" --arg s "$2" --arg a "$3" --arg m "$4" --arg d "FROM $BASE_IMAGE"$'\n'"COPY index.html /usr/share/nginx/html/index.html"$'\n' \
    '{branch: $b, commit_message: ("proof " + $m), actions: [{action: $a, file_path: "index.html", content: ($m + "\n")}]}
     + (if $s == "" then {} else {start_branch: $s} end)
     | if $s == "" and $a == "create" then .actions += [{action: "create", file_path: "Dockerfile", content: $d}] else . end')"
  gl POST "/projects/$PROJECT/repository/commits" "$json"
  want "commit to $1" 201
}

preview_field() {
  api GET "/api/v1/apps/$APP/previews"
  [ "$CODE" = 200 ] && jq -r --argjson n "$MR" --arg f "$1" '[.. | objects | select(.pr_number? == $n)][0][$f] // empty' "$WORK/body"
}
preview_active() { [ "$(preview_field status)" = active ]; }
serves() { grep -q "$1" <<<"$(curl -sS -m 10 "https://$host/" 2>/dev/null || true)"; }
attempts() { api GET "/api/v1/apps/$APP-pr-$MR/deploy-attempts" && jq '[.. | objects | select(has("status") and has("id"))] | length' "$WORK/body"; }
deliveries() { api GET "/api/v1/apps/$APP/webhook-deliveries" && jq '[.. | objects | select(has("status_code"))] | length' "$WORK/body"; }

gl POST /projects "{\"name\":\"proof-preview-$RUN\",\"visibility\":\"private\",\"initialize_with_readme\":true,\"default_branch\":\"main\"}"
want "create GitLab project" 201
PROJECT="$(jq -r .id "$WORK/body")"
repo_url="$(jq -r .http_url_to_repo "$WORK/body")"
commit main "" create "base-$RUN"

create_app "$APP" "{\"name\":\"$APP\",\"image\":\"$BASE_IMAGE\",\"port\":80}"
(umask 077; P_TOKEN="$(tr -d ' \r\n' <"$PROOF_GITLAB_TOKEN_FILE")" jq -n --arg r "$repo_url" '{repo_url: $r, branch: "main", build_type: "dockerfile", token: env.P_TOKEN}' >"$WORK/source.json")
api PUT "/api/v1/apps/$APP/git-source" "@$WORK/source.json"
rm -f "$WORK/source.json"
[ "$CODE" = 200 ] || [ "$CODE" = 201 ] || die "connect git source: HTTP $CODE"
(umask 077; jq '{url: .webhook_url, token: .webhook_secret, merge_requests_events: true, push_events: false}' "$WORK/body" >"$WORK/hook.json")
: >"$WORK/body"
jq -e '(.url | startswith("https://")) and (.token | length > 0)' "$WORK/hook.json" >/dev/null || die "the host gave no public https webhook URL and secret"
api PUT "/api/v1/apps/$APP/preview-settings" '{"enabled":true,"post_pr_comments":true}'
want "enable previews" 200
gl POST "/projects/$PROJECT/hooks" "@$WORK/hook.json"
rm -f "$WORK/hook.json"
[ "$CODE" = 201 ] || die "create webhook: HTTP $CODE"
hook="$(jq -r .id "$WORK/body")"
: >"$WORK/body"

commit "$BRANCH" main update "first-$RUN"
gl POST "/projects/$PROJECT/merge_requests" "{\"source_branch\":\"$BRANCH\",\"target_branch\":\"main\",\"title\":\"proof $RUN\"}"
want "open merge request" 201
MR="$(jq -r .iid "$WORK/body")"
wait_for "$WAIT" preview_active || die "preview never became active: $(preview_field status_reason)"
host="$(preview_field domain)"
[ -n "$host" ] || host="$(auto_host "$APP-pr-$MR")"
[ -n "$host" ] || die "the preview has no hostname"
if wait_for "$WAIT" serves "first-$RUN"; then pass "preview https://$host/ serves the merge request commit"; else die "preview does not serve the commit"; fi

updated="$(preview_field updated_at)"
builds="$(attempts)"
seen="$(deliveries)"
more_deliveries() { [ "$(deliveries)" -gt "$seen" ]; }
# edit LABEL METHOD PATH JSON: one GitLab action, then wait for its delivery.
edit() {
  seen="$(deliveries)"
  GL_AUTH="${5:-$WORK/gl-auth}" gl "$2" "$3" "$4"
  case "$CODE" in 2*) ;; *) fail "$1: GitLab answered HTTP $CODE"; return ;; esac
  if wait_for 90 more_deliveries; then pass "$1: delivered"; else fail "$1: no webhook delivery arrived"; fi
}
edit approve POST "/projects/$PROJECT/merge_requests/$MR/approve" '{}' "$WORK/gl-approver"
edit unapprove POST "/projects/$PROJECT/merge_requests/$MR/unapprove" '{}' "$WORK/gl-approver"
edit "title edit" PUT "/projects/$PROJECT/merge_requests/$MR" "{\"title\":\"proof renamed $RUN\"}"
edit "label edit" PUT "/projects/$PROJECT/merge_requests/$MR" '{"labels":"proof-label"}'
sleep 20
if [ "$(preview_field updated_at)" = "$updated" ] && [ "$(attempts)" = "$builds" ]; then pass "approvals and edits did not redeploy the preview"; else fail "the preview was redeployed without a new commit"; fi

commit "$BRANCH" "" update "second-$RUN"
if wait_for "$WAIT" serves "second-$RUN"; then pass "a new commit redeploys the preview"; else fail "the new commit is not served"; fi

gl GET "/projects/$PROJECT/hooks/$hook/events?per_page=100"
if [ "$CODE" = 200 ] && jq -e 'length > 0 and all(.[]; (.response_status | tostring | startswith("2")))' "$WORK/body" >/dev/null; then
  pass "GitLab lists $(jq length "$WORK/body") hook events, all 2xx"
else
  fail "hook events (HTTP $CODE): $(jq -r '[.[].response_status] | join(",")' "$WORK/body" 2>/dev/null || true)"
fi
: >"$WORK/body"

merged() { gl PUT "/projects/$PROJECT/merge_requests/$MR/merge" '{}' && [ "$CODE" = 200 ]; }
wait_for 90 merged || die "merge refused: HTTP $CODE $(brief)"
gone() { api GET "/api/v1/apps/$APP-pr-$MR" && [ "$CODE" = 404 ]; }
if wait_for "$WAIT" gone; then pass "preview app removed after merge"; else fail "preview app still exists"; fi
no_route() { ! serves "second-$RUN"; }
if wait_for 60 no_route; then pass "preview route no longer serves"; else fail "preview URL still serves the commit"; fi
if [ -n "$SSH_TARGET" ]; then
  left="$(host_ssh "docker ps -a --format '{{.Names}}'" | grep -c "$APP-pr-$MR" || true)"
  if [ "$left" = 0 ]; then pass "preview containers left: 0"; else fail "preview containers left: $left"; fi
else
  log "SKIP container check, set PROOF_SSH"
fi
exit "$FAIL"
