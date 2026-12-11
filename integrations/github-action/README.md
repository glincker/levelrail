# Levelrail Deploy and Report

GitHub Action to deploy a Docker image to [Levelrail](https://levelrail.com), an open source self-hosted PaaS,
with preview environments and rollback.

[Docs](https://docs.levelrail.com) &middot; [GitHub](https://github.com/glincker/levelrail) &middot; [Live demo](https://demo.levelrail.com)

It deploys an already-built image to a Levelrail app, waits for the rollout to
converge, then reports back to GitHub: a deployment status (shown on the PR's
Deployments panel) and a check run on the commit.

```yaml
- uses: glincker/levelrail/integrations/github-action@main
  with:
    api-url: ${{ secrets.LEVELRAIL_API_URL }}
    api-token: ${{ secrets.LEVELRAIL_API_TOKEN }}
    app: my-app
    image: ghcr.io/${{ github.repository }}:${{ github.sha }}
```

The job needs `permissions: { contents: read, deployments: write, checks: write }`.
See `example-workflow.yml` for push, `workflow_dispatch` and `repository_dispatch` triggers.

## Inputs

| Input | Default | Meaning |
| --- | --- | --- |
| `api-url`, `app`, `image` | required | Same as the plain deploy action |
| `api-token` | empty | Token with `read` and `deploy`, or leave empty and set `oidc: true` |
| `oidc` | `false` | Swap the job OIDC identity for a 15 minute, app-scoped token. Needs `id-token: write` and a CI trust on the app, so no long-lived secret is stored |
| `rollback-on-failure` | `false` | Redeploy the previously running image when the deploy fails or times out |
| `confirm` | `false` | Deploy into a protected environment |
| `wait` | `true` | Wait for convergence; `false` reports the check as neutral |
| `timeout` | `5m` | Rollout wait limit |
| `github-token` | `github.token` | Posts the reports; empty turns reporting off |
| `environment-url` | empty | App URL shown on the GitHub deployment |
| `sha` | PR head or pushed commit | Commit the reports attach to |
| `preview` | `false` | Deploy `image` as the pull request preview instead of the app, then comment the URL on the PR |
| `pr-number` | event PR number | Positive integer; rejected otherwise |
| `preview-teardown` | `false` | Remove the PR preview. Run it on `pull_request: closed` |

Preview mode needs `pull-requests: write` to comment; without it the URL goes to the job summary and the `preview-url` output.

Outputs: `preview-url`, `status` (`succeeded`, `failed`, `timeout`, `accepted`, `pending-approval`) and `report-warnings`.

`pending-approval` means a protected environment held the deploy: the job stays green and the check
run is neutral, but nothing is deployed until someone approves it in Levelrail. Gate later steps on
`status == 'succeeded'`.

A failed report call never changes the deploy result: the deploy stays green, the failure is
printed as a workflow warning and counted in `report-warnings`.

Which GitHub environment name is used, and whether deployments or check runs are posted,
is set per app: Deploys page in the dashboard, or `levelrail-cli apps github-actions set <app>`.
