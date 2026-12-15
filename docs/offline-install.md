---
title: "Offline install"
sidebarTitle: "Offline install"
description: Install or upgrade Levelrail on a server with no internet access from one verified bundle that holds the binaries, install.sh and the container images pinned by digest.
---

An offline bundle is one tar file made on a connected machine. The air-gapped server needs Docker and nothing else.

## Create the bundle

```bash
levelrail-cli bundle create --version X --arch amd64,arm64 --templates a,b,c --out file.tar
```

Create downloads the release binaries with their checksums, signature bundle and attestation when published, then pulls every image by digest for each architecture. It refuses an image that is not pinned. The image list comes from the built-in catalog, the build service and the agent image, so it follows the release. Releases also publish a signed `images.json` (agent and build service image ids). Create verifies it and copies it in, and fails if a pulled image does not match.

Create prints the bundle sha256 at the end. Keep it and carry it to the server over a separate channel (not inside the bundle): it is the out-of-band value the installer compares.

## Install from it

Copy `file.tar` to the server and run:

```bash
sh install.sh --bundle file.tar
```

A bundle must be signed. If the bundle has no signature bundle, or the server has no cosign, the install is refused unless you pass the sha256 that `bundle create` printed:

```bash
sh install.sh --bundle file.tar --bundle-sha256 HEX
```

`LEVELRAIL_BUNDLE_SHA256` works too. A server that has already verified a signed release never accepts an unsigned bundle, even with a matching sha256. `APP_INSTALL_VERIFY=require` ignores the sha256 and always needs the signature. The installer needs GNU tar.

Nothing is downloaded. Before any image is loaded, the installer checks every file against the manifest, rejects extra files, unsafe paths and links, and checks the binaries and `install.sh` against `checksums.txt`. It verifies the signature on `checksums.txt` offline with cosign (and on `images.json` when present, holding every image id to it). Before the first `docker load` it reads every image tar's own tags and refuses any tag other than the expected one. Then it loads the images for this host, installs the binary and turns off update checks and the remote database catalog.

## Offline signature checks need a trusted root

cosign and the built-in verifier refresh the Sigstore trust root from the network on every run, so a host without internet fails even with a primed cache. Give it the root as a file instead:

```bash
sh install.sh --bundle file.tar --sigstore-trusted-root bundle.sigstore-root.json
levelrail-cli bundle verify file.tar --sigstore-trusted-root bundle.sigstore-root.json
```

`LEVELRAIL_SIGSTORE_TRUSTED_ROOT` works too. With a root file no network is used. `bundle create` writes the creator's `trusted_root.json` next to the tar as `bundle.sigstore-root.json` and prints its sha256. This is trust material: carry it over a trusted channel, compare the sha256 on the offline host, and never take a root from the bundle itself, because a tampered bundle could bring its own. Without the flag, a cached root under `~/.sigstore/root/tuf-repo-cdn.sigstore.dev/targets/trusted_root.json` or the data dir is used only when it is root-owned and not group or world writable.

If the signature cannot be verified at all, fix the cause first (supply the trusted root above). As an explicit last resort, `APP_INSTALL_VERIFY=off` accepts the bundle on its checksums only. That removes the signature guarantee: anyone who can alter both the bundle and its checksums can install code of their choice, so use it only for a bundle you built yourself and carried over a channel you trust.

## Upgrade from it

```bash
levelrail-cli bundle apply file.tar
```

This runs the same verification, loads the images and upgrades through the normal upgrade path. It prints which installer it used: the bundle's own `install.sh` when that script supports `--bundle`, otherwise the copy embedded in the CLI (a bundle made from an older release ships a script without it).

## Updates on a host without GitHub

A host that cannot reach github.com keeps checking for and installing releases through ordered mirrors. Set the list once:

```bash
levelrail-cli settings runtime set updates.fallback_mirrors '["https://codeberg.org/glinr/levelrail/releases/download|https://codeberg.org/glinr/levelrail/raw/branch/mirror-meta/latest.json"]'
levelrail-cli settings runtime set registry.mirror_fallbacks '["docker.io/levelrail","quay.io/glinr"]'
```

Each entry is a download base (`<base>/<tag>/<asset>`), optionally followed by `|` and its `latest.json` URL. The primary source is tried first, then the entries in order. A release from a mirror must still carry a valid signature, so a mirror that serves unsigned files is skipped. Images pulled during an upgrade follow `registry.mirror_fallbacks` the same way a first install does. A host with no outbound access at all uses `levelrail-cli bundle apply` above instead, which needs neither list.

### Owner checklist for the Codeberg mirror

1. Create the Codeberg organization and a public repository named `levelrail`.
2. Create a bot user in that organization with write access to the repository, and a token for it with repository write scope.
3. Add the token as the repository secret `CODEBERG_TOKEN` and the organization name as the repository variable `CODEBERG_OWNER`. Without both, the release job skips the mirror and the release still succeeds.
4. After the first release, open the repository releases page and check the files, then open `raw/branch/mirror-meta/latest.json`.

## Use your own registry

```bash
levelrail-cli bundle push file.tar --to registry.example.com
```

Push retags every image of one architecture under your registry and prints the `registry.mirror_prefix` value to set. You can also pass `--push-to` to `bundle create`.

## Limits

`LEVELRAIL_BUNDLE_MAX_BYTES`, `LEVELRAIL_BUNDLE_MAX_FILE_BYTES` and `LEVELRAIL_BUNDLE_MAX_FILES` cap what is accepted (bytes, bytes per file, entry count); install.sh reads the byte and entry caps too. A bundle holds no secrets. The manifest is not signed. Agent and build service images are checked against the signed `images.json`. Template images are not in it, so they are covered by the bundle sha256 only: always compare it. `bundle apply` copies the bundle once to a private temp file and verifies and installs from that copy.

When the network is only partly blocked, an online install can fall back through other sources instead: see "Fallback sources" and "Image fallbacks" in [Install from mainland China](/install-from-china).
