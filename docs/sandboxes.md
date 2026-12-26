---
title: "Sandboxes"
description: "A sandbox is a short-lived copy of an environment or a single app, running on a git ref you choose."
---

A sandbox is a short-lived copy of an environment or a single app, running on a git ref you choose. It belongs to whoever created it, expires on its own and removes everything it created. Use it to try a branch or a commit without opening a pull request. For pull request previews see [Preview environments](preview-environments.md).

## Create one

```sh
levelrail-cli sandboxes create --environment env_abc --ref feature/login --ttl 2h --wait
levelrail-cli sandboxes create --app web --ref 3f2a9c1 --name try-login --env FEATURE_X=on
```

`--ttl` takes seconds (`7200`) or a duration (`2h`, `90m`). `create` returns while the sandbox is still `building`. Add `--wait` (with `--timeout`, default 15m), or run `levelrail-cli sandboxes wait <id|name>` later. It exits 0 when ready, 5 when failed or expired and 6 on timeout, and on failure prints the `apps deploys list` command for each app.

`get`, `wait`, `extend` and `rm` take an id or an exact name. If two sandboxes share the name, the command refuses and lists their ids. `list` shows the first URL and the time left.

The same call over the API is `POST /api/v1/sandboxes` with `source_environment_id` or `source_app`, `ref`, and optional `name`, `ttl_seconds` and `env`.

- The sandbox gets its own environment in the source project and a clone of every app (or the one app). Git sources point at the ref. Secret values are never copied, and a secret-backed variable cannot be overridden. Env overrides are plain variables, applied to every cloned app and never returned by the API.
- `ref` is a commit when it is 7 to 40 hex characters, otherwise a branch or tag. After cloning, every git-backed app is built and deployed from that ref through the same path as a manual redeploy, so the sandbox runs the ref and not the source image. The sandbox `status` is `building`, then `ready` or `failed` (a build error is in the app's deploy history), and `expired` after its lifetime.
- The clone reuses the source app's git credentials (deploy token, ssh deploy key, connection), so private repositories build. Credential values are copied inside the secret store and never logged or returned.
- When a preview domain is set, each cloned app that has a domain gets a host under it, named from the app and the sandbox name.
- You need the deploy ability on the source and write on its project. Every action is audited.

## Lifetime

| Setting | Default | Meaning |
| --- | --- | --- |
| `sandboxes.default_ttl_seconds` | 28800 | Lifetime when the request names none |
| `sandboxes.max_ttl_seconds` | 604800 | Longest lifetime from now, at creation and on every extend |
| `sandboxes.max_active_per_user` | 5 | Live sandboxes one user or token may own, 0 for no limit |
| `sandboxes.max_active_total` | 50 | Live sandboxes in total, 0 for no limit |
| `sandboxes.sweep_interval_seconds` | 60 | How often expired sandboxes are removed, 5 to 86400 |

Extend with `levelrail-cli sandboxes extend <id|name> --ttl 1h`. The time is added to the current expiry, and the result may not be further from now than the maximum lifetime. Delete early with `levelrail-cli sandboxes rm <id|name>`.

## Expiry

A background sweep removes expired sandboxes, their apps and their environment. It is safe to repeat: a failed teardown keeps the sandbox and is retried on the next pass. The interval is the runtime setting `sandboxes.sweep_interval_seconds`, which applies from the next pass. `APP_SANDBOXES_SWEEP_INTERVAL_SECONDS` only seeds its default.

## Who sees what

List and get return your own sandboxes. Root sees all of them. Every command takes `--json`.
