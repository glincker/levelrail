---
title: "Image signing"
description: "Check cosign key pair signatures before a deploy, per project, with off, warn and enforce modes and a dry verify command."
"og:url": "https://docs.levelrail.com/image-signing"
---

# Image signing

Levelrail can check that an image is signed with a key you trust before it deploys. Signatures are cosign key pair signatures stored in the image's own repository, so no transparency log or extra service is needed.

## Sign an image

```sh
cosign generate-key-pair
cosign sign --key cosign.key registry.example.com/team/app@sha256:<digest>
```

Keep `cosign.key` private. `cosign.pub` is the public key you give Levelrail. ECDSA P-256 keys (the cosign default) and Ed25519 keys are accepted.

## Set the policy

A policy belongs to a project and has a mode and a list of public keys.

```sh
levelrail-cli apps projects image-signing set my-project --mode warn --key-file cosign.pub
levelrail-cli apps projects image-signing get my-project
```

| Mode | Effect on a deploy |
| --- | --- |
| `off` | No check. This is the default. |
| `warn` | The check runs. A failure is recorded as an app event and an audit row and the deploy continues. |
| `enforce` | A failed check stops the deploy with the error code `image_signature_invalid` and the app event says why. |

A project with an empty mode follows the instance default, the runtime setting `security.image_signature_mode`. How long one check may read the registry is set by `policy.image_signature_timeout_seconds`.

A verified deploy records the fingerprint of the key that matched. In `enforce` mode a registry that cannot be read also stops the deploy, in `warn` mode it is recorded.

## Check an image without deploying

```sh
levelrail-cli apps projects image-signing verify my-project registry.example.com/team/app:1.4.0
```

The result is `verified` with the key fingerprint, or one of the reasons `no_signature`, `bad_signature`, `digest_mismatch`, `registry_error` and `no_keys`.

## API

- `GET /api/v1/projects/{id}/image-signing` returns the mode, the effective mode and the keys with fingerprints.
- `PUT /api/v1/projects/{id}/image-signing` replaces the mode and the keys. It needs project admin or root.
- `POST /api/v1/projects/{id}/image-signing/verify` with `{"image": "..."}` runs the dry check.

The check applies to image deploys. An image pinned by digest is checked as given, a tag is resolved to its digest first.

## Covered paths

With enforcement on, a registry image must be digest pinned and signed or the action is refused with the reason. One decision applies everywhere: enforcement is on for an app when the boot policy, the project policy or the instance setting says enforce, and the trusted keys are the boot key plus the project keys.

| Path | Check |
| --- | --- |
| Git build push, image deploy, rollback, scheduled deploy | The deploy pipeline gate on the resolved image |
| Deploy from the API, approved deploy, API rollback | The same policy on the resolved, digest pinned image before the desired image is saved |
| Deploy queued for an offline node, app update with a new image | The same policy on the requested image before it is saved |
| Promote, environment promote, scheduled deploy | The key check before the promotion |
| Create app, clone app, clone environment, clone project, canary start | The key check before the app is saved |
| Compose deploy, template install, infrastructure as code apply, sandbox create | The key check on every service image before it is saved (templates and apply reach the compose and app routes, a sandbox clones through the environment clone check) |
| Platform import apply | The key check before the repo is claimed and the app is saved, so a refusal leaves nothing behind |
| Auto rollback after a failed deploy or SLO burn, crashloop rollback, pipeline deploy steps, registry and git webhook redeploys | Every image trigger runs the shared gate by default, whether or not the caller sets a hook |
| App on a Kubernetes cluster, create and update | The key check before the manifest is applied |
| Restore a deleted app, promote approval | The key check before the image is saved |
| Approved deploy, bulk redeploy, alert rule redeploy | The same policy; a refusal is a 409 with the reason (approvals) or a refused row (bulk) |

The project of an app that is not saved yet comes from the request, so a new app follows its project policy. If the project policy cannot be read, the action is refused. Every check writes an `image.signature.checked` audit row with the app, the image reference, the outcome and the reason. No credentials are recorded.

An image with no registry digest passes only when it is a Levelrail build of that app: a signed control plane build record for the app must name its local image ID. A locally tagged image without such a record is refused while enforcing.
