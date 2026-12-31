---
title: "Connect a Git source to an existing app"
description: "Switch an app deployed from an image, upload or CLI to building from a Git repository without recreating it or losing its settings."
"og:url": "https://docs.levelrail.com/connect-git-source"
---

An app deployed from an image, an upload or the CLI can switch to building from a Git repository without being recreated. Env vars, secrets, domains, volumes and replicas stay. The running image keeps serving until the first build succeeds, and it stays in deploy history for rollback.

## Dashboard

Open the app, go to **Source** and press **Connect Git source** (the link `/apps/<name>/source?connect=1` opens the same dialog).

1. **Source.** Pick a repository from a connected provider (GitHub, GitLab, Bitbucket, Gitea) or paste a URL, then pick a branch.
2. **Review.** The dialog reads the repository and shows the detected build, what the app keeps, and every other service of the same app or compose stack with what happens to it. When the app has several services, choose which one this repository builds. The others keep their image or their own Git source unless they are listed as built from this repository.
3. **Finish.** Choose **Deploy now** to start the first build, or **Link only** to wait for the next push. After Deploy now the dialog shows the deploy status, the failing step and the error summary as they arrive on the deploy event stream, plus a link to the deploy.

Apps in a protected environment only offer Link only: push to the branch so the deploy goes through approval. If the control plane cannot read the protection state, Deploy now is refused until it can.

## CLI

```sh
# Preview what changes, nothing is saved
lrail apps git-source plan web --repo https://github.com/org/web

# Read a private GitLab, Gitea or Bitbucket Server repo with a provider connection
lrail apps git-source plan web --repo https://gitlab.com/org/private --connection gc_123

# Attach and build now
lrail apps git-source set web --repo https://github.com/org/web --branch main --deploy

# Build the connected branch again later
lrail apps git-source deploy web   # waits for the result, --wait=false to return at once
```

The plan output lists the other services of the app under `also in app`.

## API

- `POST /api/v1/apps/{name}/git-source/plan` with `repo_url`, `branch` and an optional `connection_id`. Returns the current source, what is kept, the suggestion, warnings and `group` (sibling services with `effect`: `unchanged`, `keeps_own_source` or `built_with_this_source`).
- `PUT /api/v1/apps/{name}/git-source` attaches the repository.
- `POST /api/v1/apps/{name}/git-source/deploy` builds the connected branch now.

## Repair a moved repository or renamed branch

When a repository moves or a branch is renamed, pushes stop deploying. The integrations page lists these apps under "Needs repair", grouped by repository and cause, and the attention feed raises one item per repository. The app's own git card shows the same button.

1. Press **Repair all**, check the new address and branch, then **Show plan**.
2. Read the old and new value for each app, then apply.
3. Deploy when you are ready. Saving never deploys.

```
lrail apps git-source health
lrail apps git-source repoint --from https://github.com/acme/shop --to https://github.com/acme-labs/shop --branch master=main
lrail apps git-source repoint --from https://github.com/acme/shop --to https://github.com/acme-labs/shop --yes
```

Without `--yes` only the plan is printed. An apply is refused when the plan changed after you read it.

- A saved token or connection is used only on the host and port it belongs to. Moving to another host needs a connected account on that host. The plan shows which credential each app will use, and an app whose connected account cannot be used right now is held back until you reconnect it. A source set by a team member without instance access keeps to its own credentials.
- The plan says when the last deployed commit exists there. This does not show who owns the repository, so check the address yourself. If the commit is missing or cannot be checked, confirm that app (`--confirm-unproven name`).
- An app that was changed or locked after the plan was read is skipped as `changed` or `locked`. The command exits with an error when an app could not be saved or no app was moved.
- Host bind mounts that were not approved before stay unapproved. Each moved app gets its own `git_source.repoint` entry in the audit log.
- Build settings, the webhook secret, path filters and previews are kept. The webhook is registered again.
- Git backed stacks are listed for information and are not changed.

The API is `GET /api/v1/git-sources/health` and `POST /api/v1/git-sources/repoint`. Repointing needs the `write:sensitive` ability on every app involved. The `git.source_health_cache` setting controls how long one repository lookup is reused.

## Access rules

- A provider connection token is used to read a repository only when the caller can read sensitive values, and only for an https repository URL without credentials on that connection's own host and port. Bitbucket Cloud repositories are not read before connecting yet, so their build is picked after the connect. A deploy-only token gets the plan without it, with the warning `connection_needs_read_sensitive`.
- Deploy now keeps the deploy freeze gate, the per-app build lock and the node safety checks of every other deploy.

## Related pages

- [Git integrations](/git-integrations) covers provider connections and tokens.
- [Deploy with git push](/git-push-deploy) sets up webhook deploys after you connect.
- [Roll back](/rollback) returns to an earlier deploy if the first Git build fails.

## Deploy only signed commits

An app can refuse commits that are not signed by a key you list. It is off by default and applies per app.

```
lrail commit-signing set my-app --require --keys-file allowed_signers.pub
lrail commit-signing show my-app
```

The keys are SSH public keys in authorized_keys format. The check runs on the pushed commit itself (Levelrail fetches the commit object, it does not trust the provider's "verified" flag), for push webhooks and the git poller. A refused push is reported as `commit_signature_unsigned`, `commit_signature_unknown_key`, `commit_signature_invalid`, `commit_signature_unsupported` (GPG signatures are not checked) or `commit_signature_unverifiable` (the commit could not be fetched, so nothing deploys). The API is `GET` and `PUT /api/v1/apps/{name}/commit-signing`; the number of keys is capped by `APP_COMMIT_SIGNING_MAX_KEYS`.
