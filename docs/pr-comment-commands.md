---
title: "Pull request comment commands"
description: "Redeploy, roll back or check an app from a GitHub, GitLab, Gitea or Bitbucket (Cloud or Data Center) pull request comment. Limited to users with write access, off by default, with the same policy checks."
"og:url": "https://docs.levelrail.com/pr-comment-commands"
---

A user with write access to the repository can type a command in a pull request comment and Levelrail runs it for the app connected to that repository. The feature is off for every app until you turn it on.

Commands work on GitHub, GitLab, Gitea, Forgejo, Bitbucket Cloud and Bitbucket Data Center. They need the connected account (the GitHub App, the personal access token for Data Center, or the OAuth connection for the others), because Levelrail asks the provider who the commenter is and what they may do.

GitLab, Gitea, Forgejo and Bitbucket support is beta: it is tested with sample payloads, not yet proven against a live server.

## Commands

A command is a comment line that starts with the command at the first column, outside a code block. Case does not matter. Anything else on the line makes it a normal comment.

| Command | What it does |
| --- | --- |
| `/levelrail redeploy` | Redeploys the app's tracked branch. It deploys the branch tip, not the pull request's code. |
| `/levelrail rollback` | Rolls back to the newest earlier successful deploy of a different image. |
| `/levelrail status` | Replies with the running image, the latest deploy and any freeze. Changes nothing. |
| `/levelrail ci rerun` | Reruns failed or cancelled pipeline runs of the head commit, as pull request runs. Fork runs and runs held for approval are never rerun. |
| `/levelrail ci cancel` | Cancels unfinished pipeline runs of the head commit. |
| `/levelrail preview redeploy` | Rebuilds this pull request's preview environment. Needs previews on. |
| `/levelrail help` | Replies with the supported commands. Only users with write access get the reply. |

Send one command per comment. A comment with two commands runs neither. There is no way to name an app in the comment: the app is the one whose webhook received the event.

## Re-run from the checks tab

With comment commands on, GitHub's **Re-run** buttons on a Levelrail check or check suite start the same pipeline again at the same commit.

- The signature, kill switch, permission lookup (write or admin) and rate limits are the ones comment commands use. Redelivering the same event starts nothing, and a pipeline that is already running for the commit is not started twice.
- Only pull request runs can be re-run this way, and the new run keeps the isolation level of the original. Push, manual, webhook, schedule and merge queue runs are refused: GitHub write access alone must not redeploy an old commit. Start those from Levelrail.
- Fork runs and runs held or rejected for approval are never re-run. The pull request must be open. Frozen apps run nothing.
- A check suite re-run only considers pull request runs that posted a check.
- Refusals are written to the audit log. The run records why it exists in `rerun_note`.

GitHub sends the `rerequested` events only to the GitHub App that created the check, never to a repository webhook. Levelrail receives them on the App's own webhook, `/api/v1/github-app/webhook`, which serves every app connected through that GitHub App.

- The delivery must be signed with the App's webhook secret. With no connected App or no stored secret, every delivery is rejected.
- Only `check_run` and `check_suite` re-run requests are acted on. Other events are acknowledged and dropped.
- The apps are chosen by installation and repository together: the installation must be the one that covers the repository owner, and the app's git source must be that repository. Each app still needs comment commands on.
- A repeated delivery id or body is ignored for the webhook replay window. To retry after a failed permission lookup, wait for the window to pass and redeliver.

### Existing connections

A GitHub App registered from Levelrail now has this webhook on. For an App registered earlier, open the App's settings on GitHub and:

1. Under **Webhook**, turn **Active** on and set the URL to `https://<your control plane domain>/api/v1/github-app/webhook`.
2. Set the webhook secret to the App's webhook secret. GitHub never shows a stored secret again, so if you do not have it, set a new one on GitHub, then disconnect and reconnect the App manually in Levelrail with that value.
3. Grant **Checks: read and write** and subscribe to **Check run** and **Check suite**.

`levelrail-cli github-app status` shows the webhook URL and whether a secret is stored. It cannot tell whether the webhook is active on GitHub.

## Turn it on

<Tabs>
<Tab title="UI">

Open the app, then **Previews**, and use **Pull request commands**. A second switch allows commands on pull requests from forks and stays off unless you enable it.

</Tab>
<Tab title="CLI">

```bash
levelrail-cli apps set web --pr-comment-commands on
levelrail-cli apps set web --pr-comment-commands-forks on   # optional, see the threat model
levelrail-cli apps set web --pr-comment-commands off
```

</Tab>
<Tab title="API">

```bash
curl -X PUT "$APP_API_URL/api/v1/apps/web/preview-settings" \
  -H "Authorization: Bearer $APP_API_TOKEN" \
  -d '{"pr_comment_commands": true}'
```

`pr_comment_commands_forks` works the same way. Both are `false` by default and are also returned by `GET /api/v1/apps/{name}/git-source`. Changing them needs the sensitive write ability and adds an entry to the app timeline.

</Tab>
</Tabs>

The webhook on the repository must also deliver the **Issue comments** event. A GitHub webhook Levelrail creates includes it. For an older one, run the webhook repair on the app's git source (register webhook), which adds the missing events and keeps the ones you added. You can also tick it in the repository's webhook settings.

- **GitLab:** a webhook Levelrail creates now includes comments. For an older one, open the project's **Settings**, **Webhooks**, edit the hook and turn on **Comments**.
- **Gitea and Forgejo:** the pull request events Levelrail already subscribes to include comments on pull requests. For a hook you added by hand, turn on **Pull Request Comment**.
- **Bitbucket Cloud:** a webhook Levelrail creates now includes new pull request comments. For an older one, open the repository's **Repository settings**, **Webhooks**, edit the hook and add the **Pull request: Comment created** trigger. The connected account also needs admin permission on the repository, because Bitbucket only lets admins read another user's permission. Without it every command is refused.
- **Bitbucket Data Center and Server:** a webhook Levelrail creates now includes new pull request comments. For an older one, open the repository's **Repository settings**, **Webhooks**, edit the hook and add **Pull request: Comment added**. Keep the webhook secret, because unsigned deliveries are rejected.

## Environment

| Variable | Default | Meaning |
| --- | --- | --- |
| `APP_PR_COMMENT_COMMANDS_DISABLED` | unset | Kill switch. Any true value, or a value that does not parse, turns the feature off for every app. |
| `APP_PR_COMMENT_COMMANDS_PER_PR_PER_MINUTE` | 5 | Accepted commands per pull request per minute. |
| `APP_PR_COMMENT_COMMANDS_PER_USER_PER_MINUTE` | 10 | Accepted commands per user per minute. |
| `APP_PR_COMMENT_PERMISSION_CACHE` | 1m | How long a positive permission answer is reused. |
| `APP_PR_COMMENT_LOG_RETENTION` | 720h | How long handled comment ids are remembered. |
| `APP_PR_COMMENT_RUN_TIMEOUT` | 30m | Upper bound for one command's deploy work. |
| `APP_PR_COMMENT_MAX_BODY_BYTES` | 4096 | Longest comment body that is scanned for a command. A longer comment is ignored, and audited as `body_too_large` when it mentions a command. |
| `APP_PR_COMMENT_REFUSAL_AUDIT_WINDOW` | 10m | A refused comment writes at most one audit row per app and GitHub login in this window. The next row carries a `suppressed` count of the refusals dropped in between. Redelivered comments and apps where the feature was never configured write none. |
| `APP_PR_COMMENT_REFUSAL_AUDIT_MAX_KEYS` | 10000 | Upper bound on app and login pairs tracked for that window. |

## What happens on a comment

1. The webhook signature is verified with the same per-app secret as push deploys. An unsigned or wrongly signed delivery is rejected with 401.
2. The kill switch and the app setting are checked. Off means the event is ignored.
3. Only a newly created comment on a pull request counts. Edits, deletes and plain issues are ignored, and so is a comment longer than `APP_PR_COMMENT_MAX_BODY_BYTES`.
4. Comments from bots, from GitHub Apps, and comments carrying Levelrail's own reply marker are ignored.
5. The comment id is recorded. A redelivered webhook, or an operator replay, finds it already handled and does nothing.
6. The per-user and per-pull-request limits are applied before the permission check.
7. Levelrail asks GitHub for the commenter's permission with the GitHub App token. Only `write` and `admin` pass. On GitLab the commenter must be an active member with the Developer role or higher, inherited roles included. On Gitea and Forgejo it is `write`, `admin` or `owner`, and the connected account must administer the repository to be allowed to ask. On Bitbucket it is effective `write` or `admin` (group permissions included), matched on the account id and never on the nickname, and the connected account must administer the repository. On Bitbucket Data Center it is effective `REPO_WRITE` or higher, and only for a normal user account whose username has no spaces or `@`. The answer must be for the same user id as the comment. Any error, including a timeout or a 403, refuses the command. A commenter who fails this check gets no reply.
8. Levelrail reads the pull request from the provider, not from the webhook body. It must be open, and its head repository must be the connected repository unless fork commands are on.
9. The command runs through the same code as the dashboard and records the trigger as `pr_comment` with the GitHub login as the actor, on the deploy attempt where one is created and always on the app timeline.
10. One short comment is posted with the outcome.

## Threat model

| Threat | Control |
| --- | --- |
| A forged webhook triggers a deploy | Signature verification with the per-app secret (HMAC, or the secret token on GitLab), shared with the push handler. Unsigned deliveries are rejected. |
| A drive-by commenter deploys | Write or admin permission is confirmed with GitHub for every command, cached for a short time, and fails closed on any API error. |
| A pull request from a fork runs code paths with the base repo's trust | Refused unless the owner turned on fork commands for that app. The head repository comes from the GitHub API. A deleted fork counts as a fork. |
| A bot loop, or Levelrail answering itself | Bot accounts, GitHub App comments and comments with Levelrail's reply marker are ignored. |
| Free text picks the target | The comment cannot name an app. Only the five fixed commands parse, and quoted text, indented text and code blocks never match. |
| A flood of comments | Per-user and per-pull-request limits held in bounded memory, and a bounded table of handled comment ids. |
| Replay of the same delivery | Comment ids are recorded once per app. |
| Bypassing a freeze, an approval or a policy | Freezes, running-deploy guards, protected environments and deploy policy are checked first. A frozen app, or one that needs approval, gets a reply saying why and nothing runs. There is no override from a comment. |
| Markdown, mentions or links injected through the reply | Echoed values are reduced to plain word characters, shown in code spans, and cut to a short length. |
| A stolen permission after a role change | Permission answers are cached for `APP_PR_COMMENT_PERMISSION_CACHE` only. Refusals are never cached. |
| An abused installation | `APP_PR_COMMENT_COMMANDS_DISABLED` turns the feature off for the whole control plane without a deploy. |

Every refused command writes an audit log entry with the action `pr_comment_command.refused`, the login as `github:<login>`, `gitlab:<login>`, `gitea:<login>` or `bitbucket:<name> {account id}` or `bitbucket_server:<username>`, the repository, the pull request number, the parsed command and a reason such as `commands_off`, `no_write_access`, `permission_lookup_failed`, `rate_limited_user`, `rate_limited_pull_request`, `bot`, `fork_commands_off` or `blocked` (a freeze, an approval requirement or a policy). The comment body is never stored, and every recorded value is reduced to plain characters. Comments that hold no command are not audited.

Secrets are never logged or echoed. Logs carry the app name, pull request number and GitHub login.

## What it does not do

- It does not deploy the pull request's code. `redeploy` deploys the tracked branch.
- It does not approve a deploy or override a freeze. Use the dashboard for those.
- On Bitbucket Data Center a comment on a diff line may be read like any other pull request comment.
- On Bitbucket Cloud it does not read inline comments on a diff, only comments on the pull request.
- On GitLab it does not read comments on a diff line, only comments on the merge request.
- It does not edit your repository's webhooks.
- It does not accept a command from someone who only has read or triage access.
