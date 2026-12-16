---
title: "Workload identity for running apps"
description: Give a running app signed OIDC tokens as files, so it reaches AWS, GCP, Azure or Vault with no stored secret.
"og:url": "https://docs.levelrail.com/workload-identity"
---

An app that calls a cloud API normally carries a long-lived key in its environment. Workload identity replaces that with a short-lived signed token the control plane writes into the container. The cloud side verifies it against the published public key and trusts the app by name.

It uses the same issuer and signing key as [pipeline OIDC federation](/pipelines-oidc), so the issuer URL (`APP_OIDC_ISSUER_URL`, or your dashboard URL) must be reachable by the provider.

## What the app gets

| Item | Value |
| --- | --- |
| Subject (`sub`) | `app:<project>/<app>`, with `default` when the app has no project |
| Audience (`aud`) | one token per audience you set |
| Extra claims | `app`, `project`, `environment`, `node` |
| Files | `/var/run/levelrail/identity/<audience>.jwt`, read only |
| Lifetime | `identity.token_ttl` (15m), or per app with `--ttl` |

The control plane replaces each token when 80 percent of its lifetime has passed, using an atomic rename, so the app can read the file on every request. Token values never appear in the API, logs or the dashboard.

## Turn it on

```bash
levelrail-cli apps identity my-app enable --audience sts.amazonaws.com
levelrail-cli apps identity my-app show
```

Redeploy the app once after enabling so the directory is mounted. `show` prints the issuer, the JWKS URL, the subject and a ready trust setup for AWS, GCP, Azure and Vault built from your real values. The same data is at `GET /api/v1/apps/{name}/identity`; `PUT` takes `enabled`, `audiences` and `ttl_seconds`.

```bash
levelrail-cli apps identity my-app disable
```

Disabling removes the token files within one refresh check.

## Settings

| Setting | Env seed | Default |
| --- | --- | --- |
| `identity.refresh_interval` | `APP_IDENTITY_REFRESH_INTERVAL` | 30s |
| `identity.token_ttl` | `APP_IDENTITY_TOKEN_TTL` | 15m |
| `identity.mount_path` | `APP_IDENTITY_MOUNT_PATH` | `/var/run/levelrail/identity` |

A per-app lifetime is capped by `APP_OIDC_MAX_TOKEN_TTL` (default 1h). 

## File access

Each app's token directory and files belong to the control plane user, never to everyone. When the app's configured user is numeric `uid:gid` (for example `1000:1000`), the directory is mode 0750 and the files 0640 with that numeric group, so the container user can read them through group access. In every other case (a user name, a uid without a group, group 0, or a group that cannot be set) the directory is 0700 and the files 0600, which root containers can still read. Nothing is world readable. Set the app's user as `uid:gid` if a non-root container needs its tokens.

## Limits

Tokens live on the control plane host, so an app placed on another node gets no identity mount. A reachable HTTPS issuer is required; without one, enabling is refused.
