---
title: "Offline install"
sidebarTitle: "Offline install"
description: Install or upgrade Levelrail on a server with no internet access from one verified bundle that holds the binaries, install.sh and the container images pinned by digest.
---

An offline bundle is one tar file made on a connected machine. The air-gapped server needs Docker and nothing else.

## Create the bundle

```bash
levelrail bundle create --version X --arch amd64,arm64 --templates a,b,c --out file.tar
```

Create downloads the release binaries with their checksums, signature bundle and attestation when published, then pulls every image by digest for each architecture. It refuses an image that is not pinned. The image list comes from the built-in catalog, the build service and the agent image, so it follows the release. Create prints the bundle sha256: keep it and compare it on the server.

## Install from it

Copy `file.tar` to the server and run:

```bash
sh install.sh --bundle file.tar
```

Nothing is downloaded. Before any image is loaded, the installer checks every file against the manifest, rejects extra files, unsafe paths and links, and checks the binaries and `install.sh` against `checksums.txt`. If cosign is installed it also verifies the signature on `checksums.txt` offline. If it is not, the installer says so and prints the command to verify elsewhere. Then it loads the images for this host, installs the binary and turns off update checks and the remote database catalog.

## Upgrade from it

```bash
levelrail bundle apply file.tar
```

This runs the same verification, loads the images and upgrades through the normal upgrade path.

## Use your own registry

```bash
levelrail bundle push file.tar --to registry.example.com
```

Push retags every image of one architecture under your registry and prints the `registry.mirror_prefix` value to set. You can also pass `--push-to` to `bundle create`.

## Limits

`LEVELRAIL_BUNDLE_MAX_BYTES`, `LEVELRAIL_BUNDLE_MAX_FILE_BYTES` and `LEVELRAIL_BUNDLE_MAX_FILES` cap what is accepted. A bundle holds no secrets. The manifest is not signed, so images are protected by the digests recorded at create time and by comparing the bundle sha256.

When the network is only partly blocked, an online install can fall back through other sources instead: see "Fallback sources" and "Image fallbacks" in [Install from mainland China](/install-from-china).
