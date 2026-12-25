---
title: "Build center"
description: "One place to see and control builds: the queue, running builds, history with duration and cache hit ratio, and the BuildKit cache of each node."
"og:url": "https://docs.levelrail.com/build-center"
---

One place to see and control builds: the queue, running builds, history with
duration, cache hit ratio, image size change and the node that ran each build,
plus the BuildKit cache of each node.

Open it from the dashboard under Builds, or use the CLI and API below.

## What you see

| Column | Meaning |
| --- | --- |
| Status | queued (with its place in line), running, succeeded, failed, canceled |
| Time | build duration, measured by the builder when it ran, else the deploy time |
| Cache | cached build steps over total steps |
| Image | image size, and the change against the app's previous successful build |
| Node and platform | where the build ran and the OS/arch it targeted |

A build that runs for over an hour, or a queue that waits more than five
minutes with nothing running, is flagged "may be stuck" and its Cancel button
becomes the primary action.

## Concurrency

`APP_BUILD_MAX_CONCURRENT` (default 2, 0 for unlimited) is a limit **per node**:
two nodes with a limit of 2 run up to four builds at once. Builds past the limit
wait in the queue in arrival order. The effective value can also be changed in
Settings under build performance. `APP_BUILD_TIMEOUT` still stops a single build.

## Cancel and retry

- Cancel drops a queued build or stops a running one before it can change the
  serving release. A build that already cut traffic cannot be canceled, roll
  back instead.
- Retry rebuilds the latest commit of the connected branch for a failed or
  canceled build. It needs a connected git source and is not offered for plain
  image or compose deploys.

## Failure hints

A failed build is matched against the same deterministic rules the deploy
diagnosis uses (out of disk, wrong CPU architecture, missing env and so on).
The hint shows the cause and a suggestion. When the cause is a full disk, the
row and the top of the page get a "Free build cache" button that opens the
prune preview.

## Build cache

Per node, the page and CLI list BuildKit cache records with size, last use and
whether a running build holds them. Pruning always previews first: it lists the
idle records older than the chosen age (default 168 hours) and the bytes it would
free. Records an in-flight build holds are never removed. Pruning needs a root
token. Only the control plane's own node reports its cache today, other nodes
show "not available" until the agent exposes it.

## Build network

What a build's `RUN` steps can reach. Claims here come from the code in
`internal/build`; anything that needs a real host is marked as not yet proven.

- Builds run on the BuildKit that is embedded in the node's Docker Engine,
  reached through the engine's own API. If the engine has none and
  `APP_BUILDKIT_IMAGE` names a digest-pinned image, a managed builder container
  (`levelrail-buildkitd`) is used instead. How long Levelrail waits for that
  builder is set under Settings, Deploys (the `build.buildkit_*` timeouts) and
  applies live. Levelrail does not request the
  `network.host` entitlement, so the engine decides whether `RUN --network=host`
  is allowed. We expect it to be refused by default, but that rests on the
  engine's behaviour, not on Levelrail code, and it is covered by the planned
  host probe (the `oci1` probe), which has not been run yet.
- With the default policy (`open`) Levelrail applies no restriction. A `RUN`
  step gets the engine's default build network, so it can reach whatever that
  network can route to, which may include the cloud metadata address, the
  Docker gateway and private LAN ranges. This has not been probed on a real
  host yet; treat those ranges as reachable until a probe says otherwise.
- The managed buildkitd supervisor (`internal/build/buildkitd`) starts its
  container with no network, but it is not used by the build path yet.

The policy is the runtime setting `security.build_network`. Change it in the
dashboard settings card, with `levelrail-cli settings runtime set
security.build_network none --confirm-weakening`, or through the settings API.
Moving to a weaker value (`none` to `open`) asks for confirmation in the
dashboard and API and needs `--confirm-weakening` in the CLI. A saved value
wins, is read on every build and needs no restart; `settings runtime get` shows
the effective value and whether it is saved, from the environment or the
default. `APP_BUILD_NETWORK` only seeds the default when nothing is saved and is
case-insensitive.

| Value | Effect |
| --- | --- |
| `open` (default, also when unset) | No restriction, as described above. |
| `none` | Every `RUN` step runs without a network interface. Steps that download packages (`npm install`, `pip install`) fail, so it suits builds with vendored dependencies. |
| `block-private` | Reserved for blocking metadata and private ranges while keeping the internet. No build path can enforce it yet, so builds fail with an explanation instead of running unprotected. |

How `none` is applied:

- Dockerfile builds set the frontend attribute `force-network-mode=none`. That
  attribute is only honoured by the stock `docker/dockerfile` frontend, so while
  the mode is not `open` a build is refused if its Dockerfile has a
  `# syntax=` line, or the build args contain `BUILDKIT_SYNTAX`, that names any
  other frontend image. A `docker/dockerfile` reference (with any tag or digest)
  is accepted.
- Railpack builds rewrite every exec step of the generated plan to no network.
- A build sent to a build node carries the control plane's mode. The node runs
  the stricter of that mode and its own `APP_BUILD_NETWORK`, and refuses a mode
  it does not recognise. A node whose agent predates this field does not
  advertise the `build_network` capability, so the control plane refuses to send
  it a build while the mode is not `open`; upgrade the agent first.
- If the saved setting cannot be read, or the saved or environment value is not
  one of the allowed words, the build fails with an error naming where the bad
  value came from. It never falls back to `open`.

What still uses the network under `none`, because BuildKit does it outside
`RUN` steps:

- Pulling base images named in `FROM`.
- `ADD` of an HTTP URL or a git URL.
- `COPY --from=<image>` and `RUN --mount=type=bind,from=<image>` when the source
  is an image that has to be pulled.
- Pulling the `docker/dockerfile` frontend image itself when the Dockerfile
  names one.
- Registry cache import and export when a registry cache is configured.

Whether the engine really leaves a `RUN` step with no interface under `none` is
the engine's behaviour; the host probe that checks it has not been run yet. The
default stays `open`; whether to change it is an owner decision made after that
probe.

## Platforms

A build normally targets the CPU type of the server the app runs on, shown on
every row.

### One image for Intel, AMD and ARM servers

Turn on **One image for Intel, AMD and ARM servers** in the app's build
settings, or run:

```bash
levelrail-cli apps build-settings set <app> --platforms amd64,arm64
```

From the next build on, `linux/amd64` and `linux/arm64` are built as two parts,
each on a build server of that CPU type. The control plane builds the part for
its own CPU type when no build server takes it, and the other part only when it
has emulation. Both parts go to the built-in registry, and one tag there covers
both. Moving the app to a server of the other CPU type then needs no rebuild:
the control plane sends that server the part that fits it.

What it needs:

- The built-in registry, turned on under **Settings, Registry**.
- `build.transfer_mode` set to `registry`, so builds push to it.
- `APP_REGISTRY_TOKEN_KEY_FILE` on the control plane, the path of a P-256
  private key in PEM form (`openssl ecparam -name prime256v1 -genkey -noout`).
  It signs the short push tokens. Restart after setting it.
- A public dashboard address, which the registry uses to check those tokens.

While one of these is missing, the setting cannot be turned on and the page,
the CLI and the API (`platforms_blocked`) say which one. If the registry goes
away later, the build fails with the reason. It never falls back to an image
for one CPU type.

Good to know:

- Both parts must build, or the deploy fails and the running version stays.
- Personal builders, runners started on demand and nodes with an agent too old
  to push are skipped for these builds.
- A pinned build runner builds only the part for its own CPU type.
- `runtime.platform` in the app spec wins: the image is then built for that CPU
  type only, and the build log says so.
- Builds with secret mounts work only for parts built on the control plane.
- The registry also keeps a tag per part, such as `<commit>-linux-arm64`.
  Delete the main tag, not these, or the image loses that CPU type.
- An SBOM and provenance are not collected for these builds. When build
  attestation is on and the app's scan gate blocks, the deploy is refused,
  because the image cannot be scanned.

## CLI

```
levelrail-cli builds list [--app A] [--status S] [--limit N] [--json]
levelrail-cli builds show <id> [--json]
levelrail-cli builds logs <id> [-f] [--stage NAME]
levelrail-cli builds cancel <id>
levelrail-cli builds retry <id>
levelrail-cli builds cache [--node N] [--json]
levelrail-cli builds prune [--node N] [--older-than-hours H] [--apply]
```

`logs` prints the build log, with a `[stage]` prefix and the stage cache state
(hit, miss, partial or unknown) when stages were recorded, and plain log lines
when they were not. `-f` follows a running build live and `--stage` shows one
stage. It exits 5 when the build failed or was canceled. `prune` previews unless `--apply` is given. `<id>` is the deploy id shown by
`builds list`; follow a live build log with `apps deploys logs <app> <id>`.

## API

| Route | Ability |
| --- | --- |
| `GET /api/v1/builds` | read |
| `GET /api/v1/builds/{id}` | read |
| `POST /api/v1/apps/{name}/builds/{id}/cancel` | deploy |
| `POST /api/v1/apps/{name}/builds/{id}/retry` | deploy |
| `GET /api/v1/builds/cache?node=` | read |
| `POST /api/v1/builds/cache/prune` (`apply` false previews) | write sensitive |

## MCP

`list_builds`, `get_buildkit_cache` and `preview_build_cache_prune` are read
tools. `apply_build_cache_prune` is only available in full mode.

See [build patches](build-patches.md) for a Dockerfile override and source patches per app.
