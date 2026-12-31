---
title: "How to deploy from CI in Levelrail"
sidebarTitle: "Deploy from CI"
description: "Deploy a Levelrail app from GitHub Actions with a least-privilege token: build and push an image, deploy it and check that the rollout worked."
---

After this guide a push to `main` builds an image, deploys it to your app `web` and fails the job if the rollout is not healthy.

You need an app that runs an image, a registry your CI can push to, and a control plane URL that CI can reach. If the registry is private, [add its credentials](/how-to/use-a-private-registry) first.

## Create a least-privilege token

The `deployer` preset grants only `read` and `deploy`. It cannot read secrets or change settings.

```bash
levelrail-cli tokens create --name ci-web --preset deployer --expires-in-days 30
```

The token is shown once. In your GitHub repository, add it as the secret `LEVELRAIL_TOKEN` and add the control plane URL as the variable `LEVELRAIL_API_URL`. To limit the token to one team or project, see [Use any CI](/use-any-ci#least-privilege-token).

## Add the workflow

Save this as `.github/workflows/deploy.yml`:

```yaml
name: Deploy
on:
  push:
    branches: [main]
permissions:
  contents: read
  packages: write
jobs:
  deploy:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: docker/login-action@v3
        with:
          registry: ghcr.io
          username: ${{ github.actor }}
          password: ${{ secrets.GITHUB_TOKEN }}
      - uses: docker/build-push-action@v6
        id: build
        with:
          context: .
          push: true
          tags: ghcr.io/${{ github.repository }}:${{ github.sha }}
      - run: npm install --global levelrail-cli
      - name: Deploy and wait
        env:
          LEVELRAIL_API_URL: ${{ vars.LEVELRAIL_API_URL }}
          LEVELRAIL_TOKEN: ${{ secrets.LEVELRAIL_TOKEN }}
        run: |
          levelrail-cli apps deploy web \
            --image "ghcr.io/${{ github.repository }}@${{ steps.build.outputs.digest }}" \
            --wait --timeout 10m
```

Image names must be lowercase, so write the repository name by hand if yours has capitals. Pin the CLI with `levelrail-cli@<version>` once it works. If the app is in a protected environment, add `--confirm`; a second person then approves the deploy.

## Check that it ran

The job turns red when the deploy fails (exit 7) or does not finish in time (exit 6). To look from your own computer:

```bash
levelrail-cli apps deploys list web
levelrail-cli apps status web
```

In the dashboard, open the app and go to **Deploys**. The newest row shows the image from the job.

## Frequently asked questions

### Can I avoid storing a token?

Yes on GitHub Actions, GitLab CI and CircleCI. See [OIDC support](/use-any-ci#oidc-support).

### What about other CI systems?

The same two settings and the same command work anywhere. See [Use any CI](/use-any-ci).

## Related

- [Use any CI](/use-any-ci)
- [Roll back a deploy](/how-to/roll-back-a-deploy)
- [Promote to production](/how-to/promote-to-production)
