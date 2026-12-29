---
title: "Images"
description: "See every container image on a node with its size, layers and deploy lineage, promote images by digest without a rebuild, and check signatures."
"og:url": "https://docs.levelrail.com/images"
---

Every deploy leaves an image behind. The **Images** page shows what is on a node, which apps and deploys each image came from, and what can be removed.

## Build once, promote by digest

Promoting an app from staging to production reuses the exact image staging runs. Nothing is rebuilt, so what you tested is what ships. An image pulled from a registry is pinned to its digest at deploy time, and a promotion carries that digest to the target app. The image's lineage lists the build, each promotion and each rollback.

## Where to find it

<Tabs>
<Tab title="Dashboard">

**Images** (Deploy section of the sidebar). The table lists each image with size, the apps that use it and its status. Pick a row to see:

- **Lineage**: every deploy that used the image, with app, source (git push, manual, promoted, rollback), branch, commit and time.
- **Layers**: size of each layer and its share of the image, largest first to find what to slim down.
- **Verify signature**: checks the image against your public key.

The **Free** button removes what is safe to remove, after showing you the list. Choose a node in the top right to see another server.

</Tab>
<Tab title="CLI">

```bash
levelrail-cli images list [--node N] [--keep N]
levelrail-cli images layers <image-id> [--node N]
levelrail-cli images gc [--node N] [--keep N] [--min-age-hours H] [--apply]
levelrail-cli images verify (<image-id> | --ref repo@sha256:...) [--node N]
```

`images gc` only previews until you add `--apply`. Every command accepts `--json` and `-o`. `images verify` exits non-zero when the signature is missing or does not match. `gc`, `rm` and `prune` also exit non-zero when an image they tried to remove could not be removed.

</Tab>
<Tab title="API">

```text
GET  /api/v1/images?node=&keep_per_app=
GET  /api/v1/images/layers?id=&node=
POST /api/v1/images/gc       {"node": "", "keep_per_app": 3, "min_age_hours": 24, "dry_run": true}
POST /api/v1/images/remove   {"node": "", "ids": ["sha256:..."], "include_unmanaged_unused": false, "dry_run": true}
POST /api/v1/images/verify   {"id": "sha256:...", "node": ""}
```

Listing and verifying need read access. Cleanup and removal need root.

### Lost images

The **Images** page lists app and rollback images that are no longer on the server, with **Check now** and a link to each app to rebuild or roll back. It needs root and the image protection guard.

### Removing images on purpose

Automatic cleanup never touches images this platform did not build or deploy. To clear them yourself, `POST /api/v1/images/remove` removes the images you name, or every unmanaged image no container uses with `include_unmanaged_unused`. The listing marks each image `removable` or gives a `blocked_reason`. Images used by a container (running or stopped), the live image of an app and pinned rollback targets are refused one by one without failing the rest. One request may name up to `images.remove_max_per_request` images (default 200). From the CLI: `images rm <id...>` and `images prune --unmanaged`, both showing the plan until you add `--yes`.

</Tab>
</Tabs>

## What cleanup never removes

An image is kept when any of these is true:

- it is the live image of an app
- it is a pinned rollback target
- it is one of the newest successful deploys of any app (default 3 per app)
- a container uses it
- it is younger than the minimum age (default 24 hours)
- this platform did not build or deploy it (for example a database image you pulled by hand)

Everything else is listed as removable. Set the defaults with `APP_IMAGE_KEEP_PER_APP` and `APP_IMAGE_MIN_AGE_HOURS`.

## Signature checks

Images signed with a cosign key pair (ECDSA P-256) can be verified against your public key. Set `APP_IMAGE_VERIFY_PUBKEY_FILE` to the PEM file. Verification then works from the image page and the CLI.

Set `APP_IMAGE_VERIFY_MODE=enforce` to also require a valid signature on every promotion. An image that is unsigned, signed by another key or not pinned to a registry digest is refused. Images built on the server have no registry digest and cannot be promoted while enforcement is on.

The **Validate** button in the Images page signature card (and `levelrail-cli images policy [--ref repo@sha256:...]`) checks the policy itself. It reports a key file that could not be read, enforcement requested with no usable key (nothing is enforced then), and a key loaded while enforcement is off. With a reference it also verifies that one image against your key.

## Limits

- Per node inventory works for the control plane's own node today. Remote agents answer once they report images.
- Signature checks for `require_image_signature` accept cosign key signatures, read from the `sha256-<digest>.sig` tag pushed next to the image, and keyless signatures pinned to an exact issuer and identity, read as Sigstore bundles through the registry's referrers API. Keyless checks are not yet proven against a live registry. See [Deploy policies](/deploy-policies).

## Docker engine health

The top of the Images page shows whether the Docker Engine API answers, the engine version, the node platform and how much storage can be reclaimed. When most of Docker's storage is unused, a **Free space** button opens the image cleanup. **Re-check** probes again. From the CLI:

```bash
levelrail-cli images health
```

## Dockerfile check

Paste a Dockerfile on the Images page, or run `levelrail-cli images lint ./Dockerfile`, to get hints for a root final user, a floating base tag (no tag or `:latest`), no `HEALTHCHECK`, build tools shipped in a single stage, and a missing `.dockerignore`. **Apply safe fixes** (or `--fix`) adds a non-root `USER 65532:65532` before the final `CMD` and writes a starter `.dockerignore`. Check that your app can run as that user before shipping.

## Update and architecture status

`GET /api/v1/apps/{name}/image-status` (or `levelrail-cli images status <app>`) says whether the app's tag now points at a newer digest and whether the image architecture matches the node. The app's auto-update card shows an **Update now** button when either applies. Private registry credentials are stored encrypted and used for the lookup, never returned.

## Outside images and kept copies

An image from someone else's registry can disappear while your app still runs it. Once a day each registry is asked whether the exact digest each app runs still exists. The answers are **Available**, **Tag moved**, **Gone**, **Not allowed**, **Rate limited** and **Not checked**. **Gone** means a clear "not found" for the digest, from a registry that let Levelrail read this image before or that still returns its tag to the same login. Any other "not found" stays **Not checked**, because registries give the same answer for a private image. A rate limit or an outage never replaces an earlier answer, and a registry that limits requests is left alone for `images.upstream_check_gap`.

**Keep a copy** copies the running digest into the built-in registry or a saved registry login, reads it back and records it. The copies run in the background: the command follows them, and closing the dialog or the terminal does not stop them. If a recorded copy can no longer be read, you can make a new one.

Levelrail does not switch an app to its copy by itself. The app keeps its own image name, so automatic updates work as before. To run the copy, deploy it by hand with the name `levelrail-cli images kept` shows. For a copy in a saved registry, first give the app that login with `levelrail-cli apps update web --registry-credential <name>`:

```bash
levelrail-cli apps deploy web --image <copy>
```

```bash
levelrail-cli images upstream --check
levelrail-cli images keep web --dry-run
levelrail-cli images keep --all --yes
levelrail-cli images kept
levelrail-cli images kept rm <id> --yes
```

- Only the platform of the image on this server is copied. Servers with another processor type are not covered.
- Docker Hub cannot be the destination, because it can create a public repository. Check that your licence for an image allows keeping a copy.
- The built-in registry stores copies on this server, so a copy is refused when it would take free disk space below the floor where pulls stop.
- A built-in registry that runs as a cache, or uses token sign in, cannot be the destination.
- Registry cleanup never removes the tag of a kept copy. A kept copy cannot be removed while an app runs it, waits to deploy it or may roll back to it. How far back that goes follows the app's image keep count.
- Keeping and removing need `write:sensitive` on each app named. Agent tokens cannot do either.
- Images built on this server and databases are not listed.

Settings: `images.upstream_check_interval` (0 turns the daily check off), `images.upstream_check_gap` (shortest time between two checks of one image) and `images.keep_timeout` (time limit for one copy).
