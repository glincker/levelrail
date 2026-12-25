---
title: "Azure DevOps"
description: "Deploy from Azure Repos with a personal access token, with a preview and a link comment for each pull request."
"og:url": "https://docs.levelrail.com/azure-devops"
---

Azure DevOps Services (`dev.azure.com`) and Azure DevOps Server connect with a personal access token. There is no OAuth application to register and no public domain needed to connect.

## Connect

Create a token under User settings, Personal access tokens, with the **Code (Read)** and **Code (Status)** scopes. Without Code (Status) deploys still run, and the failed status post is listed with its error. Add **Code (Read & write)** only if you want the control plane to register the service hooks for you (service hooks need project administrator rights on the project), or to open pull requests with a [build fix](/deploy-failures#fix-a-build-with-a-pull-request) or an [edited file](/git-writeback). Add **PR threads (Read & write)** if you want the preview link posted as a pull request comment.

```bash
levelrail-cli git-providers test --type azure_devops --instance-url https://dev.azure.com/ORG --pat TOKEN
levelrail-cli git-providers add --type azure_devops --instance-url https://dev.azure.com/ORG --pat TOKEN
```

The instance URL is the organization root. One connection covers every project in that organization. Connect each organization separately. The token is stored encrypted and never returned by the API.

## Use a repository as a source

Repositories are addressed as `PROJECT/repo`:

```bash
levelrail-cli git-providers repos azure_devops
levelrail-cli git-providers branches --id CONNECTION_ID --repo Shop/app
levelrail-cli git-providers use-as-source --id CONNECTION_ID --repo Shop/app --app-name shop
```

The same calls are available over the REST API under `/api/v1/git-connections` with `"provider": "azure_devops"`.

## Webhook

The control plane registers service hooks for pushes and pull requests that post to the app's webhook URL. Service hooks cannot sign payloads, so the shared secret travels as the basic-auth password and is compared in constant time. If you create the hook by hand, use the basic-auth user `webhook` and the app's webhook secret as the password, and add one hook for each of these events, limited to the repository:

- **Code pushed**
- **Pull request created**
- **Pull request updated**, change **Source branch updated**
- **Pull request updated**, change **Status changed**

A single **Pull request updated** hook for any change also works, but then votes and reviewer changes run pull request pipelines again.

Only branch pushes deploy. Tag pushes and branch deletions are acknowledged and ignored.

## Build and deploy status

Deploys and pipeline runs report their state on the commit, and on every active pull request whose source branch points at that commit. Statuses use the genre `levelrail` (for example `levelrail/deploy/shop`), so you can require one in a branch policy. They link to the app in the dashboard when a dashboard URL is set.

Turn it off per app under the app's deploy settings ("Report to the git provider"), with `levelrail-cli apps git-source settings`, or for every app with `APP_GIT_STATUS_ENABLED=false`. Only repositories in an organization you have connected are reported to.

## Pull request previews

Turn previews on for the app, and the comment and status with it:

```bash
levelrail-cli apps previews enable shop
levelrail-cli apps previews pr-status enable shop
```

A pull request into the app's branch gets its own copy of the app. New commits rebuild it, and completing or abandoning the pull request removes it. One comment on the pull request holds the state and the preview URL and is edited in place. It is posted as a closed thread, so it does not block a policy that requires resolved comments. The status is `levelrail/preview`. See [Preview environments](/preview-environments) for limits, passwords and databases.

An app connected before previews were supported only has the push hook. Register the webhook again to add the pull request hooks. This replaces the old push hook:

```bash
levelrail-cli apps git-source register-webhook shop
```

### Forks

A pull request from a fork waits for approval before it deploys, and gets no secrets. Approve it on the app's Previews page or with `levelrail-cli apps previews approve`.

The hook delivery does not reliably say whether a pull request comes from a fork, so the control plane asks Azure DevOps with the connected account:

- If that request fails, the delivery is refused with a 502 and nothing changes. Replay it from the app's webhook deliveries.
- If no connected account may be used, every pull request is treated as a fork and waits for approval. This is the case for an app whose source was set by a team member, because an instance account is never used for a team's source. No comment or status is posted there either.

## Limits

- Pull request comment commands and preview labels are not supported on Azure DevOps.
- Publishing a draft may not start a preview when drafts are skipped. Push a commit to the pull request to start it.
- Beta: verified against recorded payloads, not yet against a live organization.
