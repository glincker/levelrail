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
