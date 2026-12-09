# Levelrail

Levelrail is a self-hosted PaaS: a deployment platform you run on your own servers. Push to deploy with automatic HTTPS, logs, metrics and one-step rollback. It ships as one Go binary and needs no Kubernetes. Apache 2.0.

This image is the Levelrail control plane. Use it to deploy Docker Compose apps and git push deploys from your own infrastructure.

## Quick start

For a single server, the installer sets up Docker and a systemd unit:

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/checksums.txt
grep ' install.sh$' checksums.txt | sha256sum -c -  # macOS: shasum -a 256 -c -
sudo sh install.sh
```

To run the control plane as a container instead, see the Docker guide: https://docs.levelrail.com/docker

## Pull

```bash
docker pull levelrail/levelrail:latest
docker pull ghcr.io/glincker/levelrail:latest
```

Both registries carry the same multi-arch image (`linux/amd64`, `linux/arm64`) with the same digest, signed with cosign.

## Tags

| Release | Image tags, the same on every registry |
| --- | --- |
| Stable (git tag `vX.Y.Z`) | `X.Y.Z` and `latest` |
| Prerelease (git tag `vX.Y.Z-rc.N`) | `X.Y.Z-rc.N` and `beta` |
| Manual build of `main` | `edge` |

Image tags carry no `v`; git and GitHub release tags keep it. Releases up to 1.6.2 also have older tag forms, which stay published. `:X` and `:X.Y` stay at 1.6.2 and no longer move, so pin `:X.Y.Z` or use `:latest`.

Pin an exact `X.Y.Z` tag or a digest for anything that must not move.

## Links

- Release notes for this tag: https://github.com/glincker/levelrail/releases/tag/@TAG@
- Documentation: https://docs.levelrail.com
- Source and issues: https://github.com/glincker/levelrail
- Website: https://levelrail.com
- Node agent image: https://hub.docker.com/r/levelrail/levelrail-agent
