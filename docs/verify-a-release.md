---
title: "Verify a release"
description: "Check that a Levelrail binary or image came from this repository's release workflow: checksum, cosign signature, build provenance and SBOM, with exact commands."
"og:url": "https://docs.levelrail.com/verify-a-release"
---

Every release is built by one GitHub Actions workflow, `.github/workflows/release.yml`. This page shows how to check a download or an image against it. The installer and `levelrail self-upgrade` run the checksum and signature checks for you. Use the commands below when you want to check by hand, for example before you copy a binary onto an air-gapped host.

## What is signed

| Artifact | What the workflow does | How you check it |
| --- | --- | --- |
| `checksums.txt` | Lists the SHA-256 of every CLI, agent and control plane binary and the install scripts. Signed with cosign (keyless), bundle published as `checksums.txt.sigstore.json`. | `cosign verify-blob`, then `sha256sum --check` |
| Release binaries | A GitHub build provenance attestation is created for every file listed in `checksums.txt`. | `gh attestation verify` |
| Container images `levelrail` and `levelrail-agent` | The manifest list digest is signed with cosign (keyless). | `cosign verify` |
| `images.json` | A signed index of the server, agent and build service image ids for the release, built by `scripts/release-images-index`. Signed with cosign (keyless), bundle published as `images.json.sigstore.json`. Offline bundles check pulled images against it, and container upgrades pull the server image by the digest it names. | `cosign verify-blob` |
| npm packages | Published with npm provenance (`npm publish --provenance`). | `npm audit signatures` |
| Image SBOM and provenance | BuildKit attaches an SPDX SBOM and SLSA provenance (`mode=max`) to each image. | `docker buildx imagetools inspect` |

Signing is keyless. There is no long-lived key to rotate or lose. The signature proves the file was produced by a run of this repository's release workflow on GitHub.

Releases cut before signing was added carry no bundle.

## Verify a binary

You need `curl`, `cosign`, `sha256sum` and, for the last step, the GitHub CLI (`gh`).

```bash
V=<version>   # the release tag, for example the newest one on the releases page
BASE=https://github.com/glincker/levelrail/releases/download/$V
curl -fsSLO $BASE/checksums.txt -O $BASE/checksums.txt.sigstore.json -O $BASE/levelrail-linux-amd64

cosign verify-blob --bundle checksums.txt.sigstore.json \
  --certificate-identity-regexp '^https://github\.com/glincker/levelrail/\.github/workflows/release\.yml@refs/(tags/v.*|heads/main)$' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  checksums.txt

sha256sum --check --ignore-missing checksums.txt

gh attestation verify levelrail-linux-amd64 --repo glincker/levelrail
```

To check the provenance without querying the attestation API (for example from files you carried to an offline host), download the bundle published with the release and pass it to `gh`:

```bash
curl -fsSLO $BASE/levelrail.intoto.jsonl
gh attestation verify levelrail-linux-amd64 --repo glincker/levelrail --bundle levelrail.intoto.jsonl
```

Releases cut before the bundle was published do not carry this file.

Read the steps in order:

1. `cosign verify-blob` proves `checksums.txt` was signed by the release workflow of this repository.
2. `sha256sum --check` proves your binary matches a line in that file.
3. `gh attestation verify` proves GitHub recorded a build provenance attestation for the binary from this repository.

Stop at the first step that fails and do not run the binary.

## Verify an image

```bash
cosign verify ghcr.io/glincker/levelrail:latest \
  --certificate-identity-regexp '^https://github\.com/glincker/levelrail/\.github/workflows/release\.yml@refs/(tags/v.*|heads/main)$' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

Use `ghcr.io/glincker/levelrail-agent` for the node agent. The Docker Hub mirror (`docker.io/levelrail/levelrail`) carries the same digest, and the release workflow signs that copy as well, so the same identity verifies there too. The optional Quay.io mirror is signed the same way when it is configured. Tags are listed in [Installing](/installing#option-2-docker). Pin an exact `:X.Y.Z` tag for anything that must not move, because `:latest` and `:beta` change.

| Release | Image tags, the same on every registry |
| --- | --- |
| Stable (git tag `vX.Y.Z`) | `X.Y.Z` and `latest` |
| Prerelease (git tag `vX.Y.Z-rc.N`) | `X.Y.Z-rc.N` and `beta` |
| Manual build of `main` | `edge` |

Image tags carry no `v`; git and GitHub release tags keep it. Releases up to 1.6.2 also have older tag forms, which stay published. `:X` and `:X.Y` stay at 1.6.2 and no longer move, so pin `:X.Y.Z` or use `:latest`.

## Read the SBOM and provenance

SBOM (SPDX) and provenance (SLSA) are BuildKit attestations inside the image. `cosign download sbom` does not find them. Read them with:

```bash
docker buildx imagetools inspect ghcr.io/glincker/levelrail:latest --format '{{ json .SBOM }}'
docker buildx imagetools inspect ghcr.io/glincker/levelrail:latest --format '{{ json .Provenance }}'
```

## What the server checks for you

`install.sh` and `install-cli.sh` always check the SHA-256 checksum. For releases from 0.2.0 on they refuse to install when `checksums.txt.sigstore.json` cannot be downloaded. The signature itself is verified when `cosign` is available, and `install.sh` installs a pinned `cosign` when it is missing unless you pass `--no-cosign`. A mirror on a host without `cosign` installs with a warning. `APP_INSTALL_VERIFY=off` leaves only the checksum check. `levelrail self-upgrade` and the dashboard upgrade verify the signature inside the server and need no `cosign` binary. After the first verified signature the host is pinned and refuses unsigned releases. The settings and the escape hatches are in [Installing](/installing#verifying-release-binaries).

### The CLI installer

`install-cli.sh` and `install-cli.ps1` always check the SHA-256 checksum and refuse to install when it is missing or wrong. Without `cosign` they say so and verify the checksum only. When a release should carry a signature but the bundle cannot be fetched, the install stops. `install-cli.ps1` installs per user, refuses to replace a `levelrail-cli.exe` that does not answer `version` like Levelrail, and leaves an existing `lrail.exe` it did not create untouched. There is no supported way to skip verification.

## Pinned images

Levelrail pulls the images it starts itself by digest, so a tag that moves later cannot change what runs.

- **Node agent image.** The release workflow builds the agent image first and bakes its digest into the control plane image. A release build refuses to publish when that digest is empty. The Docker and SSH join commands then name the agent as `ghcr.io/glincker/levelrail-agent:<tag>@sha256:...`. Only the default agent image is pinned; an image you set yourself is left as you wrote it.
- **Helper images.** The short lived helpers the control plane runs (Alpine for volume and certificate chores, the registry image, and the network diagnosis image) are pinned to a multi-arch index digest, with the tag kept for reading.
- **See it.** Open **Add node** and read the image in the Docker command. The digest after `@` is the one the control plane will pull. Compare it with the digest `cosign verify` accepts for the release.
- **Binary builds.** A control plane built without a digest pulls the agent by tag and logs a warning. Set `LEVELRAIL_AGENT_IMAGE_DIGEST` on the control plane to a full `sha256:` digest to pin it; the variable wins over a built-in value.
- **Rotate.** The digests change only with a new release, so upgrading the control plane moves the pin. To move one node to a new agent, run its new join or re-enroll command, which carries the new digest.

## Using a mirror

A mirror changes where bytes come from, not what they must be. Keep these rules:

- Binaries: set `LEVELRAIL_RELEASE_BASE_URL` (from v0.9.4) to a host that holds `checksums.txt` and `checksums.txt.sigstore.json` unchanged. The installer verifies both whatever host served them.
- Images: pull by digest (`image@sha256:...`) and run `cosign verify` against that digest. A copy made with `skopeo copy --all --preserve-digests` keeps the digest and the signature tags, so the same signature stays valid. `docker pull` then `docker push` changes the manifest and breaks it.
- Third party mirrors such as DaoCloud are unofficial and community run. Trust the digest and signature, not the mirror.
- Do not use release proxy services for binaries. They can alter files and the project does not recommend them.

The full setup is in [Install from mainland China](/install-from-china).

## What this does not cover

- A valid signature says where a file was built. It does not say the code is free of bugs or vulnerabilities.
- It does not cover your own apps or the images you deploy. Build provenance for those is a separate, weaker record: see [Supply chain](/supply-chain).
- The SBOM and provenance attached to images are not checked by a separate signature command on this page.
- The identity pattern accepts the release workflow of this repository run from any `v` tag or from `main`. Pin an exact tag in the pattern if you need to accept one release only.
- No third-party review of the build pipeline is claimed.

## Related

- [Security overview](/security)
- [Supply chain](/supply-chain)
- [Threat model](/threat-model)
- [Security advisories](/security-advisories)
