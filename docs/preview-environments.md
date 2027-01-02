---
title: "Preview environments: setup and controls"
sidebarTitle: "Preview environments"
description: Run a copy of an app for each pull request with its own URL, caps and optional database, and have it torn down automatically when the pull request closes.
"og:url": "https://docs.levelrail.com/preview-environments"
---

A preview environment is a running copy of an app for one pull request. Levelrail deploys it when the pull request opens or gets new commits, and tears it down when the pull request closes or merges.

Previews are off until you turn them on for an app. Each app opts in on its own.

For the default resources, data, secrets and password rules in one place, see [Preview defaults and safety](/previews). The thumbnail of an app shown in its deploy history is a different feature, see [Deploy thumbnails](/deploy-previews).

Previews are password protected by default. The username is `preview`. Get the generated password with **Reveal** on the app's Previews page or with `levelrail-cli apps preview-policy reveal-gate-password web`. To share a preview openly, run `levelrail-cli apps previews settings web --gate=false`. Details are in [Password protection](/previews#password-protection).

<CardGroup cols={3}>
<Card title="Use it for" icon="code-pull-request">

Reviewing a change on a real URL before it merges.

</Card>
<Card title="Needs" icon="git-branch">

An app connected to a git repository.

</Card>
<Card title="Ends" icon="trash">

The preview is removed when the pull request closes or merges.

</Card>
</CardGroup>

## Quick start

1. Connect your app to a git repository ([git integrations](/git-integrations)).
2. Run `levelrail-cli apps previews enable web`.
3. Open a pull request, then run `levelrail-cli apps previews list web` to get the preview URL.

## Turn it on

Connect the app to a git repository first (see [git integrations](/git-integrations)). Then:

```sh
levelrail-cli apps previews enable web
levelrail-cli apps previews list web
levelrail-cli apps previews disable web
```

`list` with no app name shows previews across every app you can read.

## Lifecycle

- **Opened or reopened** deploys a preview. A new push to the pull request redeploys it. An update with no new commit, such as a title edit, leaves a running preview alone, and approval events are accepted and ignored.
- **Closed or merged** tears it down, whether or not it merged.
- **Deleting the app** tears down its previews and branch deploys. Undoing the delete does not bring them back.
- **Teardown** removes the preview app, its containers, its disposable databases, and its env overrides.
- **Stale sweep** tears down previews that have had no updates for their TTL. The default is 7 days. Set it per app with `--ttl-hours`, or for the whole control plane with the runtime setting `deploy.preview_ttl_hours` (`levelrail-cli settings runtime set deploy.preview_ttl_hours 72`, applies on the next sweep; 0 keeps the startup default) or `APP_PREVIEW_TTL` (a Go duration such as `168h`). A per-app value wins. The sweeper runs every hour by default, set by `APP_PREVIEW_SWEEP_INTERVAL`.
- A preview stuck in deploying longer than `APP_PREVIEW_STUCK_AFTER` (default 30 minutes) is marked failed by the startup sweep.

Manual controls:

```sh
levelrail-cli apps previews teardown web 42
levelrail-cli apps previews extend web 42 --hours 48
levelrail-cli apps previews redeploy web 42 --wait
levelrail-cli apps previews stop web 42
levelrail-cli apps previews wake web 42
levelrail-cli apps previews sweep
```

`levelrail-cli apps previews open web 42` opens the preview's URL in your browser (`--print` prints it instead). `levelrail-cli apps previews logs web 42 --follow` streams its container logs.

`teardown` removes one pull request's preview now. `extend` keeps one preview past its TTL. `sweep` removes every stale preview across all apps.

## Limits

Two caps bound how many previews run at once:

- `APP_PREVIEW_ENV_MAX_PER_APP` (default 10) caps live previews per app.
- `APP_PREVIEW_ENV_MAX_TOTAL` (default 50) caps live previews on the control plane.

A value of 0 turns that cap off. An app can set its own per-app cap with `--max-previews`, where 0 means the platform cap applies.

When a cap is full, the app's `on_limit` decides what happens:

```sh
levelrail-cli apps previews limits web --on-limit evict_oldest   # default: remove the oldest live preview
levelrail-cli apps previews limits web --on-limit reject         # refuse the new preview
levelrail-cli apps previews limits                               # platform-wide usage and caps
```

A preview that the cap rejects is recorded with the status `limit_reached` and the reason.

### Resource budget

A budget caps what all previews together may reserve, so previews cannot crowd out production. It is off by default.

```sh
levelrail-cli settings runtime set preview.budget_memory_mib 4096
levelrail-cli settings runtime set preview.budget_cpu_millis 2000
```

A new preview that does not fit is held with the reason, or queued when `on_limit` is `queue`. The budget never stops or removes a running preview, and a new push to a live preview is not held. `levelrail-cli apps previews limits` shows what is reserved.

## Search engines

Preview and branch deploy hosts answer with `X-Robots-Tag: noindex` and serve a `robots.txt` that disallows everything. The parent app is not affected. Turn this off with the setting `deploy.preview_noindex` (on by default). Static site previews are not covered yet.

## Compose apps from git

A compose app connected to a repository can have previews too. Each pull request
gets a full copy of the stack from the compose file at the pull request head,
named `<app>-pr-<number>`.

- Services, the network, named volumes and generated `SERVICE_*` secrets belong
  to the preview. It starts with empty volumes and never mounts production data.
- No production environment variables are passed in. The file can read
  `PREVIEW_PR_NUMBER`, `PR_NUMBER`, `PREVIEW_BRANCH` and `PREVIEW_URL`. A
  required variable with no default makes the preview fail.
- Only one service gets the preview address: the one that has a domain in
  production, else one the file gives a domain.
- Published host ports are dropped, host directory mounts are refused, extra
  privileges are not granted, and each service runs one replica under the preview
  resource ceiling.
- The preview belongs to the production app's project, so its deploy policy,
  signature rules and quota apply. Organization and project shared variables are
  not passed to it, but the variables of the app's Preview environment do reach
  compose previews, including approved fork ones. All production services must be in the same project.
- The whole stack is capped by `preview.compose_max_services`,
  `preview.compose_max_memory_mib` and `preview.compose_max_cpu_millis`.
- Services with `build:` are built from the pull request head. Their images belong
  to the preview and are named `<app>-pr-<number>-<service>`. Build arguments can
  read only the preview variables above, never the app's own variables. A held
  fork pull request builds nothing until someone approves it.
- A preview cannot run an image this server built for another app, including the
  production copy of the same app. Registry images work as before.
- Single files mounted from the repository, `configs:` with `file:` and `env_file:`
  are read from the pull request head too.
- Closing the pull request removes the services, volumes, generated secrets and
  the images built for it.

## Fork pull requests

By default a pull request from a fork is held. It does not deploy until someone approves it. Approve a held pull request once with:

```sh
levelrail-cli apps previews approve web 42 --sha <commit> --yes
```

`--sha` is the full head commit you reviewed (`head_sha` in `apps previews list web --json`). If the pull request got a newer commit, the approval is refused.

Add `--share-secrets` to give that one deploy the app's environment variables and secrets. Without it, a fork preview gets no app environment.

To skip the hold for forks, set `--allow-forks`. Forks then deploy without approval but still get no app environment. Only `--fork-secrets` gives fork previews the app's environment and secrets, so turn it on only if you accept that a fork's code runs with them:

```sh
levelrail-cli apps previews settings web --allow-forks
levelrail-cli apps previews settings web --fork-secrets
```

## Database strategy

Each preview can get a database. The default is `none`, which gives the preview no database.

```sh
levelrail-cli apps previews settings web --database fresh
levelrail-cli apps previews settings web --database seed --seed-database web-db
```

| Strategy | What the preview gets |
| --- | --- |
| `none` | No database. This is the default. |
| `shared` | The app's production database. Writes from the preview land in production, so use this only when that is what you want. |
| `fresh` | An empty database of the same engine and version, created for this preview and removed with it. |
| `seed` | A fresh database seeded from the latest backup of `--seed-database`, or of the app's own database when no name is given. Seeding stops after `APP_PREVIEW_SEED_TIMEOUT` (default 30 minutes). |

The strategy applies to single-service apps. A multi-service app, or an app whose `app.yaml` declares `databases:`, uses that file instead. Mark a database with `ephemeralInPreviews: true` there to give every preview its own copy.

### Workers in previews

Previews start no worker processes. To test queue features, turn them on:

```sh
levelrail-cli apps previews settings web --database fresh --run-workers
```

In the dashboard the switch is "Run workers in previews" on the app's Previews page. Turn it off with `--run-workers=false`, which also stops the workers of previews that are already running.

- It needs the `fresh` database strategy and a single-service app. `seed` is refused, because the copy can hold pending jobs from production. A preview seeded before you switched to `fresh` keeps its data, so its workers stay off until you reopen the pull request. Workers start only after the preview's own database is attached and any migration command has succeeded. If that cannot be confirmed, the preview comes up without workers and its status says why.
- Each worker runs once, within the preview's memory and CPU limits. A worker scaled to zero on the app stays at zero.
- Fork pull requests never run workers, also not after approval or with fork secrets on.
- **Shared queues are not isolated.** Workers use the preview's variables. A queue, mail or payment service that production also uses is reached from the preview. Give the preview its own values with preview environment overrides. Redis URLs inherited from production are removed like other database settings.
- Workers do not start while a secret or Vault variable cannot be read, or holds a database address you did not set for previews. The preview status names the variable, never its value.
- Rolling a preview back stops its workers. They start again with the next push.

## Resources, idle sleep, and visibility

- Each preview gets 256Mi of memory and 0.25 CPU by default. Change them with `--memory` and `--cpu`.
- A preview sleeps after 30 minutes without requests. Change it with `--idle-sleep-minutes`, or for the control plane with `APP_PREVIEW_IDLE_SLEEP_MINUTES`.
- Search engines do not index preview URLs by default. Add `--allow-indexing` to allow it.
- Basic auth is on by default, with the username `preview` and a generated password you can [reveal](/previews#reveal-the-password). Set your own with `--gate-username` and `--gate-password` (a password you set cannot be read back), or turn it off with `--gate=false`. The previews list shows a badge per preview with a domain: Basic auth on or Public, read from that preview's own `gated` flag. Against an older server without the flag, it falls back to the app setting (including Gate needs a password when the gate is on and no password is stored). The previews list API and the CLI table also carry a per-preview `gated` flag (GATED column), true when that preview's own domain currently sits behind basic auth or a sign-in gate. It is a flag only, never the credentials, and read-only users see it too.

```sh
levelrail-cli apps previews settings web --memory 512Mi --cpu 0.5 --idle-sleep-minutes 60
levelrail-cli apps previews settings web --gate-username reviewer --gate-password "$PREVIEW_GATE_PASSWORD"
```

Run `levelrail-cli apps previews settings web` with no policy flag to see the current values.

## Preview mail

Turn on **Catch preview mail** under Preview limits and safety, or from the CLI:

```sh
levelrail-cli apps previews settings web --catch-mail
```

From the next preview deploy, each preview gets its own mail inbox and its SMTP variables point there. With a preview domain set, the inbox has its own address behind the preview password, and the preview's status shows it. Mail an app sends through a mail provider's HTTP API is not caught, and the preview's status warns when it finds such a key. Turning the setting off removes the inbox and its messages on the next preview deploy.

## Pull request feedback

Previews can report back to the git provider (GitHub, GitLab, Bitbucket, Gitea, Forgejo or Azure DevOps): a commit status on each deploy, and one pull request comment that is updated in place. This is off by default and opts in per app:

```sh
levelrail-cli apps previews pr-status enable web
levelrail-cli apps previews pr-status disable web
```

Azure DevOps needs extra token scopes and, for apps connected earlier, a new webhook registration. See [Azure DevOps](/azure-devops#pull-request-previews).

The control plane can switch commit statuses and deployments off for every app with `APP_GIT_STATUS_ENABLED=false`.

## Environment overrides for one pull request

Set a value for one pull request only, for example to point one preview at a staging API. The override takes precedence over the app's environment for that pull request, and applies on its next deploy.

```sh
levelrail-cli apps pr-env set web FEATURE_FLAG --pr 42 --value on
levelrail-cli apps pr-env set web API_KEY --pr 42 --value sk-test-123 --secret
levelrail-cli apps pr-env list web --pr 42
levelrail-cli apps pr-env clear web <id> --pr 42
```

A secret is stored encrypted and its value is not returned by `list`. Use `--secret` for anything sensitive.

## Branch deploys

A branch deploy gives a branch a stable URL of its own. It is separate from pull request previews and rebuilds on every push to the branch.

```sh
levelrail-cli apps branch-deploys set web --mode patterns --branch staging --branch "feature/*"
levelrail-cli apps branch-deploys list web
levelrail-cli apps branch-deploys delete web staging
```

- `--mode` is `off`, `all`, or `patterns`. Only `all` and `patterns` give branches a deploy. In `patterns`, a pattern is an exact branch name or a glob where `*` matches any characters, including `/`. The production branch never gets one.
- A branch deploy is removed when the branch is deleted, or after 14 days with no push. `APP_BRANCH_DEPLOY_TTL` changes the idle time.
- Repeat pushes of one commit are folded: if a branch is still deploying a commit and the same commit arrives again within the coalesce window (for example a push and a variable change together), the repeat is skipped with an "already deploying this commit" note. The window is the runtime setting `deploys.coalesce_window` (default `15s`, from `1s` to `10m`, applies to the next push, environment seed `APP_DEPLOY_COALESCE_WINDOW`). Change it under Settings > Runtime settings, Deploys card, or with `levelrail-cli settings runtime set deploys.coalesce_window 30s`.
- `APP_BRANCH_DEPLOY_MAX_PER_APP` (default 10) caps live branch deploys per app. A push past the cap is ignored with a note.
- Branch-scoped env overrides are set with `levelrail-cli apps branch-env`.

### Preview a folder from your computer {#preview-a-folder}

Try a change on the server before you push it. Run this in the project folder:

```sh
levelrail-cli deploy --preview
```

The folder is uploaded, built and started next to the app with its own URL, which is printed when it is ready. The app itself is not changed.

- The name defaults to your user name and the current git branch, for example `dana/new-header`. Send the folder again to update the same preview, or pick a name with `--preview=NAME`.
- In the dashboard, use **New preview** on the app's **Previews** page and pick a folder or a `.zip`, or give images your CI built. Files that usually hold secrets, such as `.env` and key files, are left out of a picked folder before it is sent.
- The folder is built the way the app is: one service, a static site, every service of a multi-service app, or the compose file found in the folder.
- The app's plain variables are passed. Its secret and Vault values and the shared variables are not, because anyone who can deploy can send a folder. Set what the preview needs as preview variables.
- It follows the branch deploy rules: same limits, password protection, database setting, cap per app and idle time. It shows on the **Previews** page and in `apps branch-deploys list`, marked as sent from a computer.
- Remove it on the **Previews** page or with `levelrail-cli apps branch-deploys delete <app> <slug>`. The command prints that line for you.
- The app must exist. A multi-service app needs a connected repository or a compose file. Apps that require signed commits are refused, also when only one of their services does. So are apps in a protected environment or a deploy freeze.
- A compose folder that holds files which usually carry secrets is refused. Leave them out and send the values as variables.
- The API is `POST /api/v1/apps/{name}/branch-deploys/local` with a `name`, the `upload_hash` of an earlier upload and a `build` with a `type` of `dockerfile`, `railpack`, `static` or `compose`. An empty type builds it like the app.

### A database for each branch

By default a branch deploy gets no database of its own. Choose a strategy to give each branch one:

```sh
levelrail-cli apps branch-deploys set web --mode patterns --branch staging --database fresh
```

| `--database` | What each branch gets |
| --- | --- |
| `none` | No branch database. This is the default. |
| `fresh` | An empty database with the engine and version of the app's attached database. |
| `seed` | A copy of the latest backup. This copies production data, so set masking rules on the source database first if it holds personal data. The source and the required masking profile come from the app's preview policy (`--seed-database`), else the app's own database. |

- Copying any database other than the app's own attached one, through `--seed-database` or `seedFrom: latest`, needs export access to it. The access of whoever saved the setting is checked again on each copy. If it is gone, or the setting predates this check, nothing is copied until someone with access saves the setting again. A branch database that already exists stays connected.
- The database is created on the first push, kept with its data on later pushes, and never seeded twice.
- Deleting the app deletes its branch databases right away. Undoing the delete does not bring them back, and the delete response lists them as `branch_databases` under `will_not_restore`.
- Changing masking rules can replace a seeded branch database. If it was copied before its source had masking rules, the next push removes it with everything written to it, because it holds unmasked data. Delete the branch deploy and push again to get a masked copy. A copy that was already masked is kept.
- It is deleted, with its data, when the branch deploy is removed: branch deleted, idle TTL reached, or `apps branch-deploys delete`. A removal that could not finish is retried by the preview sweep. Only databases created for that branch are deleted. If the name is already used by another database, that one is left alone and the branch gets none.
- Changing the setting applies to branch deploys that have no database yet. Existing ones keep theirs until the branch deploy is removed.
- Production database variables are never passed to a branch by default, with any strategy, also when the preview policy is `shared`. To give a branch a database of your choice, set a preview or branch variable override for it. With `fresh` or `seed`, the app's `migrate_command`, if set, runs on every push.
- A multi-service app, or an app whose `app.yaml` declares `databases:`, gets one for each database marked `ephemeralInPreviews: true`. `seedFrom` there is used only with `seed`. `migrate_command` does not run for these apps, and `isolatedInPreviews` applies to pull request previews only.

## Migration step and prebuilt images

Two optional settings per app, both off by default. They are set through `PUT /api/v1/apps/{name}/preview-policy` (`migrate_command`, `migrate_timeout_seconds`, `image_tag_template`).

- **Migration step.** `migrate_command` (for example `npm run migrate`) runs once through `sh -c` inside the preview's container, after the database strategy has been applied and before the preview is marked active. The container carries the preview's environment. If the command exits non-zero or times out, the preview is marked failed and the masked output tail is the failure reason, shown in the preview list and the pull request comment. The timeout is `migrate_timeout_seconds`, else `APP_PREVIEW_MIGRATE_TIMEOUT` (default 10 minutes). The wait for the container to be running is `APP_PREVIEW_MIGRATE_WAIT` (default 2 minutes). It applies to single-service previews, not static or multi-service ones. With the `seed` strategy the restore finishes first (bounded by `APP_PREVIEW_SEED_TIMEOUT`), the command then runs in a container started after the database env was attached, and a seed that cannot run (no runner, no backup, low disk, restore error) fails the preview instead of migrating an empty database. If the migration or the seed fails, the preview's own database is removed and the live app and its database are not touched. With the `fresh` strategy the command waits until the new PostgreSQL, MySQL or MariaDB database accepts connections (`pg_isready`, `mysqladmin ping` or `mariadb-admin ping` inside its container, bounded by the migrate timeout) and the preview fails if it never does. `fresh` with another engine fails, since readiness cannot be checked. The `shared` strategy (it would migrate the production database) and `databases:` in `app.yaml` fail with a message saying so. The `seed` and `fresh` paths are built and tested with a fake runner, not proven against a live database. Set it from the CLI with `apps previews settings <app> --migrate-command ... --migrate-timeout ...`.
- **Prebuilt image.** `image_tag_template` deploys a registry image for the pull request with no build, for example `ghcr.io/org/app:pr-{number}`. Placeholders are `{number}`, `{sha}`, `{short_sha}` and `{branch}`, and at least one is required. Set it with `--image-tag-template`. Your CI must push that tag before the pull request event arrives, or the deploy fails. It applies to single-service previews.

## Static site previews

When an app's build type is static (single service), a preview publishes the pull request's head commit as its own static site named `<app>-pr-<number>`. The live site, its route and its release history are not touched. Closing the pull request, the stale sweep and `apps previews teardown` remove the preview's site row, route and files. The basic auth gate (on by default) is created and enforced on static previews the same way as on container previews. If the gate cannot be created (no username, no stored password, no master key), the preview is not published and is marked failed with the reason, rather than served publicly. A forward-auth gate on the preview's domain is not enforced on static routes, so the preview is refused with a clear error instead. Built and tested, not proven on a real host.

## Pull request comment commands

Comment commands are off until you turn them on per app, and `APP_PR_COMMENT_COMMANDS_DISABLED=true` switches them off for the whole control plane:

```sh
levelrail-cli apps set web --pr-comment-commands on
levelrail-cli apps set web --pr-comment-commands-forks on   # also accept them on fork pull requests
```

A command is a line at the start of a pull request comment, outside code fences, with nothing after the verb. Exactly one command per comment, otherwise nothing runs.

| Comment | Effect |
| --- | --- |
| `/levelrail status` | Read-only status reply. |
| `/levelrail redeploy` | Redeploys the app. |
| `/levelrail rollback` | Rolls back to the earlier deploy. |
| `/levelrail preview redeploy` | Redeploys this pull request's preview (previews must be enabled). |
| `/levelrail help` | Lists the commands. |

The commenter must have `write` or `admin` permission on the repository, (on GitLab, the Developer role or higher), checked against the provider for each command and refused if the lookup fails. Comments from bots and GitHub Apps are ignored, each comment id runs once, and per-pull-request and per-user rate limits apply (`APP_PR_COMMENT_COMMANDS_PER_PR_PER_MINUTE`, `APP_PR_COMMENT_COMMANDS_PER_USER_PER_MINUTE`). The commands work on GitHub, and in beta on GitLab, Gitea, Forgejo, Bitbucket Cloud and Bitbucket Data Center (see [Pull request comment commands](/pr-comment-commands) for the webhook trigger and permission Bitbucket needs). There is no `/destroy` or `/deploy` command: teardown stays with closing the pull request or the CLI. Built and tested, not proven on a real host.

## Replay live traffic against a preview

Start a request capture on the app, then choose **Replay live traffic** on a preview, or run `levelrail-cli apps previews replay <app> <pr>`. Recently captured GET and HEAD requests go to the live app and to the preview without visitor credentials. Writes are never replayed.

The result is a verdict with its numbers, such as "12 replayed, 1 differ, of 40 eligible":

| Verdict | Meaning |
| --- | --- |
| same | Every compared request had the same status, content type and JSON shape |
| different | At least one request differed, or the preview did not answer it |
| inconclusive | Nothing was proved, for example no request was eligible, the live app did not answer, or both sides refused |

The report holds paths, statuses, timings and JSON key paths, never bodies, headers or query strings. Slower responses are counted but do not change the verdict. The CLI exits 1 unless the verdict is same. The runtime settings `deploy.preview_replay_max_requests`, `deploy.rehearsal_ignore_keys`, `deploy.rehearsal_slow_percent` and `deploy.rehearsal_slow_floor_ms` control the run.

## Not yet

- **Migration step with `shared`, `app.yaml` databases or a `fresh` database of another engine.** `migrate_command` works with the `none` and `seed` strategies, and with `fresh` on PostgreSQL, MySQL and MariaDB. With the others the preview fails with a message saying so.
- **Previews on Bitbucket Server and Data Center.** Comment commands work there, pull request previews do not.

## Preview host templates

By default a preview is served on a generated host. To choose the pattern, set a host template and the domain it renders under:

```
levelrail-cli apps previews settings web --host-template 'pr-{number}.{domain}' --wildcard-domain example.com
```

This renders `pr-12.example.com` for pull request 12. `{branch}` (reduced to one DNS label) works too. The template must contain `{number}` or `{branch}`, and the domain must be one of the app's own domains or a subdomain of one, so a template can never put a preview on a host the app does not own. The domain is checked again at deploy time; if it no longer matches, the preview falls back to the default host. Point a wildcard DNS record at the server for the domain, or let automatic DNS handle each host. An empty template clears the setting.

## Skip draft pull requests and chosen services

Turn on "Skip previews for draft pull requests" (setting `deploy.preview_skip_drafts`, off by default) and a draft pull request or merge request gets no preview until it is marked ready for review. For a multi-service app, `levelrail-cli apps previews settings web --exclude-services worker,docs` leaves those services out of every preview. An empty value clears the list, and at least one service must remain.

## Require a label

Set `require_label` on the app's preview policy (`PUT /api/v1/apps/{name}/preview-policy`, up to 100 characters, no control characters) or run `levelrail-cli apps previews settings web --require-label preview`. A pull request or merge request then gets a preview only when it carries that label. The match ignores case, so `Preview` matches `preview`. An empty value clears the gate, and every pull request builds again.

### Trigger filters

By default previews build for pull requests into the app's tracked branch. The preview policy takes four more fields, all optional and all set with `PUT /api/v1/apps/{name}/preview-policy` or `levelrail-cli apps previews settings`:

| Field | CLI flag | Meaning |
| --- | --- | --- |
| `target_branches` | `--target-branches` | Globs for the branch a pull request targets, for example `main`, `release/*`. Empty means the tracked branch. |
| `head_include` | `--head-include` | Globs the head branch must match. Empty allows every head branch. |
| `head_exclude` | `--head-exclude` | Globs that never get a preview, for example `dependabot/*`. Wins over `head_include`. |
| `require_labels` | `--require-labels` | A pull request needs any one of these labels. The single `require_label` still works and counts as one more entry. |

Globs use Go `path.Match` rules, so `*` does not cross a `/`. An invalid pattern is refused with a 400 that names it. The order is: draft check, branch filters, then labels. A filtered pull request is acknowledged with the reason in the webhook response and builds no preview.

- A pull request without the label is ignored, and the webhook reply says that previews build once it is added.
- Adding the label starts the build. On GitHub, a "labeled" event for any other label is ignored, so unrelated labels do not redeploy the preview. Pushes to a labeled pull request build as usual.
- With no gate set, a "labeled" event on GitHub is ignored too.
- Draft pull requests are still skipped first when "Skip previews for draft pull requests" is on, then the label is checked.
- Closing a pull request always removes its preview. Changing or clearing the gate only affects later events and does not touch previews that already exist.

| Provider | Label gate |
| --- | --- |
| GitHub | Applied |
| GitLab | Applied |
| Other providers | Never gated, their webhook payload has no labels |

In the dashboard, the same setting is the "Required label" field on the app's Previews page, in the preview policy card (shown for apps with pull request previews), next to "Services left out". Each field has its own Save button, enabled once the value differs from what is saved, and a toast confirms "Preview settings saved." The label hint reads: "Only pull requests with this label get a preview, and adding it starts the build. GitHub and GitLab only. Empty builds every pull request." "Services left out" takes comma separated service names of a multi-service app (placeholder `worker, docs`) and is the same list as `--exclude-services` above. Its hint reads: "Comma separated services of a multi-service app that previews skip. At least one must remain."

`apps previews create --wait [--timeout 5m]` blocks until the preview is healthy and prints its URL (`--json` includes `url`); exit 0 healthy, 5 failed or held, 6 timed out.

For short-lived copies of an environment or app on any git ref, with an owner and an expiry, see [Sandboxes](sandboxes.md).

## Next steps

- [Preview defaults and safety](/previews): data, secrets and passwords.
- [Deploy safety](/deploy-safety): approvals and freeze windows for production.
