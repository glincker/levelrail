<div align="center">
<p><a href="https://levelrail.com"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/assets/brand/levelrail-lockup-dark.svg"><img src="docs/assets/brand/levelrail-lockup.svg" alt="Levelrail by GLINR Studios" height="72"></picture></a></p>
<p><strong>Deploy apps to your own server with git push. Light enough for a small VPS.</strong><br>
A lightweight, self-hosted deployment platform that idles at 223 MB of RAM (1 vCPU Ampere A1 VM, <a href="docs/performance.md">measured</a> 2026-11-18). One Go binary gives you 660+ one-click apps, free HTTPS, databases, previews and instant rollbacks.</p>
<p><code>brew install levelrail</code> &middot; <a href="#install"><b>Install</b></a> &middot; <a href="https://demo.levelrail.com"><b>Try the live demo</b></a></p>
<p>
  <a href="https://github.com/glincker/levelrail/stargazers"><img src="https://img.shields.io/github/stars/glincker/levelrail?style=flat&logo=github" alt="GitHub stars"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/glincker/levelrail" alt="License: Apache 2.0"></a>
  <a href="https://github.com/glincker/levelrail/releases"><img src="https://img.shields.io/github/v/release/glincker/levelrail?include_prereleases&label=release" alt="Latest release"></a>
  <a href="https://formulae.brew.sh/formula/levelrail"><img src="https://img.shields.io/homebrew/v/levelrail?logo=homebrew&amp;label=homebrew" alt="Homebrew formula"></a>
  <a href="https://github.com/glincker/levelrail/actions/workflows/ci.yml"><img src="https://github.com/glincker/levelrail/actions/workflows/ci.yml/badge.svg" alt="CI status"></a>
  <a href="https://www.bestpractices.dev/projects/17503"><img src="https://www.bestpractices.dev/projects/17503/badge" alt="OpenSSF Best Practices"></a>
  <a href="https://deepwiki.com/glincker/levelrail"><img src="https://deepwiki.com/badge.svg" alt="Ask DeepWiki"></a>
  <a href="https://demo.levelrail.com"><img src="https://img.shields.io/badge/demo-demo.levelrail.com-2f6feb" alt="Live demo"></a>
  <a href="https://www.reddit.com/r/Levelrail/"><img src="https://img.shields.io/badge/reddit-r%2FLevelrail-FF4500?logo=reddit&logoColor=white" alt="Levelrail on Reddit"></a>
  <a href="https://glama.ai/mcp/servers/glincker/levelrail"><img src="https://glama.ai/mcp/servers/glincker/levelrail/badges/score.svg" alt="Levelrail MCP server on Glama" height="20"></a>
</p>
<p>
  <a href="https://levelrail.com?utm_source=github&amp;utm_medium=readme&amp;utm_campaign=nav">Website</a> &middot;
  <a href="https://docs.levelrail.com?utm_source=github&amp;utm_medium=readme&amp;utm_campaign=nav">Docs</a> &middot;
  <a href="#install">Install</a> &middot;
  <a href="#quickstart">Quickstart</a> &middot;
  <a href="#what-sets-levelrail-apart">Why Levelrail</a> &middot;
  <a href="docs/faq.md">FAQ</a> &middot;
  <a href="docs/roadmap.md">Roadmap</a> &middot;
  <a href="https://github.com/glincker/levelrail/discussions">Discussions</a>
</p>
<!-- i18n-nav:start -->
<sub>English &middot; <a href="docs/i18n/README.zh-Hans.md">简体中文</a> &middot; <a href="docs/i18n/README.es.md">Español</a> &middot; <a href="docs/i18n/README.pt-BR.md">Português (BR)</a> &middot; <a href="docs/i18n/README.de.md">Deutsch</a> &middot; <a href="docs/i18n/README.fr.md">Français</a> &middot; <a href="docs/i18n/README.ja.md">日本語</a> &middot; <a href="docs/i18n/README.ru.md">Русский</a></sub>
<!-- i18n-nav:end -->
<a href="https://demo.levelrail.com"><img src="docs/assets/brand/social/hero-2560x1280-light.jpg" alt="Levelrail: a lightweight, self-hosted deployment platform. Try the live demo." width="880"></a>
</div>

Levelrail is an open source, self-hosted PaaS that fits in one Go binary. It is a lighter alternative to Coolify, Dokku, Dokploy, CapRover and Kamal, and it gives you the Heroku, Vercel, Netlify or Railway workflow on servers you own: push to git, get a build, HTTPS and a URL.

Running your own apps usually means gluing together Docker, a reverse proxy, certificates, CI, backups, a database and some monitoring, then keeping all of it patched. Levelrail is that glue, already assembled. The control plane idles at 223 MB of RAM (1 vCPU Ampere A1 VM, [measured](docs/performance.md) 2026-11-18), so a small VPS or a spare homelab machine is enough, and you can add more servers later with the node agent (beta). It suits solo developers, small teams, homelabs and agencies, and coding agents can drive it through an MCP server.

## Install

**On a Linux server (amd64 or arm64, systemd), run this as a user that can use `sudo`:**

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh && sudo sh install.sh
```

The installer is saved to disk before it runs, so you can read it first. It checks the host, installs the control plane binary and a systemd unit, and prints a setup link for the admin account. If Docker or Podman is already there it uses it, and it installs Docker (through `get.docker.com`) only when neither is found. Re-running it is safe. `sudo sh install.sh check` shows what it would do without changing anything.

Pick a channel: <a href="#install-server">Server</a> &middot; <a href="#install-docker">Docker</a> &middot; <a href="#install-cli-sh">CLI script</a> &middot; <a href="#install-cli-windows">Windows</a> &middot; <a href="#install-homebrew">Homebrew</a> &middot; <a href="#install-npm">npm</a> &middot; <a href="#install-scoop">Scoop</a> &middot; <a href="#install-debian">deb</a> &middot; <a href="#install-fedora">rpm</a> &middot; <a href="#install-arch">Arch</a> &middot; <a href="#install-nix">Nix</a> &middot; <a href="#install-desktop">Desktop</a>

<a id="install-server"></a>

### <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/linux/default.svg" alt="Linux" title="Linux" width="20" height="20" /> Server on Linux

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh && sudo sh install.sh
```

[install.sh](https://github.com/glincker/levelrail/releases/latest/download/install.sh), [checksums.txt](https://github.com/glincker/levelrail/releases/latest/download/checksums.txt)

<a id="install-docker"></a>

### <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" title="Docker" width="20" height="20" /> Docker images

```bash
docker pull ghcr.io/glincker/levelrail:latest
```

[GHCR](https://github.com/glincker/levelrail/pkgs/container/levelrail), [Docker Hub](https://hub.docker.com/r/levelrail/levelrail) (`levelrail/levelrail`), agent image `levelrail-agent`. Run command: [Docker](docs/docker.md)

<a id="install-cli-sh"></a>

### <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/light.svg" alt="macOS" title="macOS" width="20" height="20"></picture> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/linux/default.svg" alt="Linux" title="Linux" width="20" height="20" /> CLI script for macOS and Linux

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install-cli.sh && sh install-cli.sh
```

[install-cli.sh](https://github.com/glincker/levelrail/releases/latest/download/install-cli.sh), [levelrail-cli-darwin-arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-darwin-arm64), [levelrail-cli-darwin-amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-darwin-amd64), [levelrail-cli-linux-amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-linux-amd64), [levelrail-cli-linux-arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-linux-arm64)

<a id="install-cli-windows"></a>

### <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/windows/default.svg" alt="Windows" title="Windows" width="20" height="20" /> CLI script for Windows

```powershell
irm https://github.com/glincker/levelrail/releases/latest/download/install-cli.ps1 | iex
```

[install-cli.ps1](https://github.com/glincker/levelrail/releases/latest/download/install-cli.ps1), [levelrail-cli-windows-amd64.exe](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-windows-amd64.exe), [levelrail-cli-windows-arm64.exe](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-windows-arm64.exe)

<a id="install-homebrew"></a>

### <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/homebrew/default.svg" alt="Homebrew" title="Homebrew" width="20" height="20" /> Homebrew (CLI)

```bash
brew install levelrail
```

[homebrew-core formula](https://formulae.brew.sh/formula/levelrail). Node agent on macOS: `brew install glincker/tap/levelrail-agent` ([tap](https://github.com/glincker/homebrew-tap))

<a id="install-npm"></a>

### <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/npm/default.svg" alt="npm" title="npm" width="20" height="20" /> npm (CLI)

```bash
npm install --global levelrail-cli
```

[levelrail-cli](https://www.npmjs.com/package/levelrail-cli)

<a id="install-scoop"></a>

### <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/windows/default.svg" alt="Windows" title="Windows" width="20" height="20" /> Scoop (CLI)

```powershell
scoop bucket add glincker https://github.com/glincker/scoop-bucket; scoop install levelrail-cli
```

[bucket](https://github.com/glincker/scoop-bucket)

<a id="install-debian"></a>

### <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/debian/default.svg" alt="Debian" title="Debian" width="20" height="20" /> Debian and Ubuntu package (node agent)

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-amd64.deb && sudo dpkg -i levelrail-agent-linux-amd64.deb
```

[levelrail-agent-linux-amd64.deb](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-amd64.deb), [levelrail-agent-linux-arm64.deb](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-arm64.deb)

<a id="install-fedora"></a>

### <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/fedora/default.svg" alt="Fedora" title="Fedora" width="20" height="20" /> Fedora and RHEL package (node agent)

```bash
sudo rpm -i https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-amd64.rpm
```

[levelrail-agent-linux-amd64.rpm](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-amd64.rpm), [levelrail-agent-linux-arm64.rpm](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-arm64.rpm)

<a id="install-arch"></a>

### <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/archlinux/default.svg" alt="Arch Linux" title="Arch Linux" width="20" height="20" /> Arch Linux PKGBUILD (CLI)

```bash
curl -fsSL -o PKGBUILD https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-bin.PKGBUILD && makepkg -si
```

[levelrail-cli-bin.PKGBUILD](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-bin.PKGBUILD)

<a id="install-nix"></a>

### <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/nixos/default.svg" alt="Nix" title="Nix" width="20" height="20" /> Nix flake (CLI)

```bash
mkdir levelrail-cli && cd levelrail-cli && curl -fsSL -o flake.nix https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli.flake.nix && nix --extra-experimental-features 'nix-command flakes' profile install path:.
```

[levelrail-cli.flake.nix](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli.flake.nix)

<a id="install-desktop"></a>

### <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/light.svg" alt="macOS" title="macOS" width="20" height="20"></picture> Desktop app for Apple silicon Macs

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/download/desktop/v0.1.0/Levelrail_0.1.0_arm64.dmg && open Levelrail_0.1.0_arm64.dmg
```

[Levelrail_0.1.0_arm64.dmg](https://github.com/glincker/levelrail/releases/download/desktop/v0.1.0/Levelrail_0.1.0_arm64.dmg)

Every binary, script and `checksums.txt` is on the [latest release](https://github.com/glincker/levelrail/releases/latest). To check a download first, see below.

<details>
<summary>Advanced: verify the installer against checksums.txt first</summary>

Download, verify and run as three separate steps, with no pipe to a shell.

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/checksums.txt
grep ' install.sh$' checksums.txt | sha256sum -c -
sudo sh install.sh
```

On macOS use `shasum -a 256 -c -` instead of `sha256sum -c -`. `checksums.txt` is signed with cosign keyless (`checksums.txt.sigstore.json` sits next to it). See [Installing](docs/installing.md#verifying-release-binaries) for how to check the signature.

</details>

## A quick look

```mermaid
flowchart LR
  push["git push"] --> build["Build"] --> deploy["Deploy"] --> live["Live on HTTPS"]
  deploy -. "fails its health check" .-> back["Rolled back"]
```

<p align="center"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/assets/readme/carousel-dark.webp"><img src="docs/assets/readme/carousel-light.webp" alt="Levelrail dashboard tour: dashboard, live deploy logs, databases, branches, SQL console and schema map" width="880"></picture></p>

<p align="center">
<a href="docs/assets/screenshots/dashboard-home.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/assets/readme/thumb-1-dashboard-home-dark.webp"><img src="docs/assets/readme/thumb-1-dashboard-home-light.webp" alt="Dashboard" width="136"></picture></a>
<a href="docs/assets/screenshots/deploy-live-log.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/assets/readme/thumb-2-deploy-live-log-dark.webp"><img src="docs/assets/readme/thumb-2-deploy-live-log-light.webp" alt="Deploys with live logs" width="136"></picture></a>
<a href="docs/assets/screenshots/databases-list.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/assets/readme/thumb-3-databases-list-dark.webp"><img src="docs/assets/readme/thumb-3-databases-list-light.webp" alt="Databases" width="136"></picture></a>
<a href="docs/assets/screenshots/database-branches.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/assets/readme/thumb-4-database-branches-dark.webp"><img src="docs/assets/readme/thumb-4-database-branches-light.webp" alt="Database branches" width="136"></picture></a>
<a href="docs/assets/screenshots/database-sql-editor.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/assets/readme/thumb-5-database-sql-editor-dark.webp"><img src="docs/assets/readme/thumb-5-database-sql-editor-light.webp" alt="SQL console" width="136"></picture></a>
<a href="docs/assets/screenshots/database-schema-map.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/assets/readme/thumb-6-database-schema-map-dark.webp"><img src="docs/assets/readme/thumb-6-database-schema-map-light.webp" alt="Schema map" width="136"></picture></a>
</p>

**Get started:** [install on a Linux server in one line](#install), [try the live demo](https://demo.levelrail.com) first, or follow [First 15 minutes](docs/first-15-minutes.md). Coming from Coolify, Dokku, Dokploy, CapRover, Kamal, Heroku, Railway, Netlify, Vercel or Cloud Run? The [side by side pages](docs/comparison.md) cover each: [Coolify](docs/coolify-alternative.md), [Dokku](docs/dokku-alternative.md), [Dokploy](docs/dokploy-alternative.md), [CapRover](docs/caprover-alternative.md), [Kamal](docs/kamal-alternative.md), [Heroku](docs/heroku-alternative.md), [Railway](docs/railway-alternative.md), [Netlify](docs/netlify-alternative.md), [Vercel](docs/vercel-alternative.md), [Cloud Run](docs/cloud-run-alternative.md).

v1.x. Single-server is production ready, multi-node is beta. Levelrail works with the Kubernetes clusters and cloud accounts you already have, and every feature carries a stable, beta or experimental label in [Feature status](docs/feature-status.md).

<p align="center"><sub>Levelrail is an actively maintained product of <a href="https://glinr.com">GLINR Studios</a>, with frequent releases. See the <a href="https://github.com/glincker/levelrail/releases">releases</a> and the <a href="CHANGELOG.md">changelog</a>.</sub></p>

## Quickstart

You need a Linux server (amd64 or arm64) with systemd and root. Levelrail runs apps in containers: the installer uses the Docker or Podman already on the host and installs Docker only if neither is found. Open ports 80 and 443. Install first with one of the options in [Install](#install).

1. Open the setup link the installer prints and choose a password. That creates the admin account.
2. In the dashboard, copy the login line from the **Connect your CLI** card and run it (it looks like `levelrail-cli login --api-url http://127.0.0.1:8080 --code ABCD-EF23`).
3. Deploy your first app:

```bash
levelrail-cli import https://github.com/your-org/your-app --deploy
```

If something fails, run `levelrail-cli doctor` and see [Installing](docs/installing.md#troubleshooting). Next: [First 15 minutes](docs/first-15-minutes.md). CLI only: `brew install levelrail` or `npx levelrail-cli --help`.

Want a look first? [Try the live demo](https://demo.levelrail.com), a hosted read-only demo of the dashboard with fictional data ([how it runs](docs/run-a-read-only-demo.md)).

## Where you can use it

| Surface | Start | Docs |
| --- | --- | --- |
| Web dashboard | Open the setup link the installer prints | [First 15 minutes](docs/first-15-minutes.md) |
| CLI | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/default.svg" alt="Apple" title="Apple" width="20" height="20"> `brew install levelrail`, `npx levelrail-cli --help` or `npm install --global levelrail-cli` | [Installing](docs/installing.md) |
| HTTP API | Bearer token, `/api/v1` | [API reference](docs/api-reference.md) |
| Terraform and OpenTofu | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/terraform/default.svg" alt="Terraform" title="Terraform" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/opentofu/default.svg" alt="OpenTofu" title="OpenTofu" width="20" height="20"> `source = "glincker/levelrail"` | [Terraform provider](docs/terraform-provider.md) |
| MCP and coding agents | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/default.svg" alt="MCP" title="MCP" width="20" height="20"> 259 tools | [MCP](docs/mcp.md) |
| Mobile API (beta, off by default) | Enable in Settings, Beta features | [Mobile API](docs/mobile-api.md) |
| Desktop runtime on Mac (experimental) | Private Linux VM on your Mac | [Desktop runtime](docs/desktop-runtime.md) |

## What you get

Maturity follows [Feature status](docs/feature-status.md).

| Area | In one line | Works with |
| --- | --- | --- |
| [Deploy](docs/deploying-apps.md) | Git push from GitHub, GitLab, Bitbucket, Gitea or Forgejo, readiness-gated rollouts, one-step rollback, previews and canaries | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github/default.svg" alt="GitHub" title="GitHub" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitlab/default.svg" alt="GitLab" title="GitLab" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/bitbucket/default.svg" alt="Bitbucket" title="Bitbucket" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitea/default.svg" alt="Gitea" title="Gitea" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" title="Docker" width="20" height="20"> |
| [Sleep when idle](docs/sleep-when-idle.md) | Idle apps stop, use no memory or CPU, and wake on the next request | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" title="Docker" width="20" height="20"> |
| [Cloudflare Tunnel](docs/cloudflare-tunnel.md) | Built in: paste a tunnel token and publish with no open inbound port | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cloudflare/default.svg" alt="Cloudflare" title="Cloudflare" width="20" height="20"> |
| [Templates](docs/template-catalog.md) | 660+ templates in the catalog, 346 with a recorded real-engine pass | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/postgresql/default.svg" alt="PostgreSQL" title="PostgreSQL" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/redis/default.svg" alt="Redis" title="Redis" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/grafana/default.svg" alt="Grafana" title="Grafana" width="20" height="20"> |
| [Edge and HTTPS](docs/domains-and-ingress.md) | Automatic certificates including wildcards, firewall, bot lists, per-domain headers and redirects | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/letsencrypt/default.svg" alt="Let's Encrypt" title="Let's Encrypt" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cloudflare/default.svg" alt="Cloudflare" title="Cloudflare" width="20" height="20"> |
| [Nodes and clouds](docs/node-provisioning.md) | Join any Linux host with a token, provision nodes at 6 clouds (beta), existing Kubernetes clusters as targets (experimental) | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/hetzner/default.svg" alt="Hetzner" title="Hetzner" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/digitalocean/default.svg" alt="DigitalOcean" title="DigitalOcean" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/aws/default.svg" alt="AWS" title="AWS" width="20" height="20"> |
| [Databases and backups](docs/managing-databases.md) | 13 engines, backups to S3-compatible, R2 or local disk, [restore drills](docs/prove-your-backups-work.md) | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/postgresql/default.svg" alt="PostgreSQL" title="PostgreSQL" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mysql/default.svg" alt="MySQL" title="MySQL" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mariadb/default.svg" alt="MariaDB" title="MariaDB" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mongodb/default.svg" alt="MongoDB" title="MongoDB" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/redis/default.svg" alt="Redis" title="Redis" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/aws-amazon-simple-storage-service/default.svg" alt="Amazon S3" title="Amazon S3" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/minio/default.svg" alt="MinIO" title="MinIO" width="20" height="20"> |
| [Observability](docs/observability.md) | Built-in metrics, log search, alerts to 18 channel kinds, OTLP ingest, status page. Grafana reads logs through a [Loki-compatible API](docs/loki-api.md) | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/grafana/default.svg" alt="Grafana" title="Grafana" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/prometheus/default.svg" alt="Prometheus" title="Prometheus" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/slack/default.svg" alt="Slack" title="Slack" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/discord/default.svg" alt="Discord" title="Discord" width="20" height="20"> |
| [Security and access](docs/identity-and-access.md) | OAuth and OIDC sign-in, passkeys, TOTP, IAM policies, hash-chained audit log | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github/default.svg" alt="GitHub" title="GitHub" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitlab/default.svg" alt="GitLab" title="GitLab" width="20" height="20"> |
| [Automation](docs/cli-reference.md) | CLI, HTTP API, [Terraform and OpenTofu provider](docs/terraform-provider.md), 259 [MCP tools](docs/mcp.md) for coding agents | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/terraform/default.svg" alt="Terraform" title="Terraform" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/opentofu/default.svg" alt="OpenTofu" title="OpenTofu" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/default.svg" alt="MCP" title="MCP" width="20" height="20"> |

<details>
<summary>All deploy features</summary>

- Git push or webhook deploys from GitHub, GitLab, Bitbucket, Gitea and Forgejo. See [Git integrations](docs/git-integrations.md) and [Git push deploy](docs/git-push-deploy.md).
- Dockerfile, Compose and Railpack builds (Railpack is beta) with a build queue. See [Build Center](docs/build-center.md).
- Readiness-gated rollouts and one-step rollback. See [Zero-downtime deploys](docs/zero-downtime-deploys.md) and [Rollback](docs/rollback.md).
- Canaries and split tests. See [Canary deploys](docs/canary-deploys.md) and [Split testing](docs/split-testing.md).
- Preview environments per pull request: stable on GitHub, beta on GitLab and Bitbucket. See [Deploy previews](docs/deploy-previews.md).
- Deploy approvals and deploy freezes. See [Deploy safety](docs/deploy-safety.md).
- Functions in Node, Python or Go (beta). See [Functions](docs/functions.md).
</details>
<details>
<summary>All template details</summary>

- 660+ catalog entries in 22 categories.
- 346 entries have a recorded real-engine pass.
- 228 entries are marked preview: installable, with no recorded pass yet.
</details>
<details>
<summary>All edge features</summary>

- Embedded ingress with automatic TLS through HTTP-01 and DNS-01 wildcards.
- Per-domain headers, forwarders, geo rules, caching and redirects. See [Domain traffic controls](docs/domain-traffic-controls.md).
- Firewall rules, IP lists, browser challenge, bot lists and attack mode. See [Firewall](docs/firewall.md).
- Per-app rate limits and deny lists (beta). See [Abuse defense](docs/abuse-defense.md).
- Round-robin balancing across replicas. See [Load balancing](docs/load-balancing.md).
- Private networks and a WireGuard mesh (beta). See [Multi-node](docs/multi-node.md).
</details>
<details>
<summary>All node and cloud features</summary>

- Provision nodes at Hetzner, DigitalOcean, AWS, Azure, GCP or Oracle Cloud (beta).
- Join any Linux host with a single-use token over mTLS. See [Add a node anywhere](docs/add-node-anywhere.md).
- DNS at Cloudflare and Route53, image registries on ECR, Artifact Registry and ACR. See [Cloud integrations](docs/cloud-integrations.md) for per-cloud status.
- Works with the clusters and cloud accounts you already have (experimental): connect existing Kubernetes clusters and deploy to them, off by default. See [Kubernetes clusters](docs/kubernetes-clusters.md).
</details>
<details>
<summary>All data and backup features</summary>

- 13 database engines in code. 9 are live-verified. 4 (Meilisearch, Qdrant, Typesense, Memcached) are built but not yet live-verified.
- Backups to S3-compatible, R2 or local targets. See [Backups and storage](docs/backups-and-storage.md).
- Restore drills that prove a backup works. See [Prove your backups work](docs/prove-your-backups-work.md).
- Point-in-time recovery for Postgres.
</details>
<details>
<summary>All observability features</summary>

- Built-in metrics, log search and log archive. See [Log explorer](docs/log-explorer.md) and [Log archive](docs/log-archive.md).
- OTLP ingest. See [OTLP ingest](docs/otlp-ingest.md).
- Public status page. See [Status page](docs/status-page.md).
- Deploy traces and traffic export. See [Deploy trace](docs/deploy-trace.md) and [Traffic export](docs/traffic-export.md).
- Alerts to 18 notification channel kinds. See [Alerts](docs/alerts.md).
- HTTP, TCP, heartbeat and TLS uptime monitors (experimental). See [Monitors](docs/monitors.md).
</details>
<details>
<summary>All security and access features</summary>

- Passwords, passkeys and TOTP.
- OAuth sign-in with 20 providers plus generic OIDC. See [OIDC](docs/sso-oidc.md).
- SAML and SCIM (beta, off by default). See [SAML and SCIM](docs/sso-saml.md).
- IAM policies and teams. See [Teams and roles](docs/teams-and-roles.md).
- Hash-chained audit log. See [Audit log](docs/audit-log.md).
- Encrypted secrets. See [Environment and secrets](docs/environment-and-secrets.md).
- Signed releases. See [Verify a release](docs/verify-a-release.md).
</details>
<details>
<summary>All automation features</summary>

- `levelrail-cli` and an HTTP API. See [API reference](docs/api-reference.md).
- Terraform and OpenTofu provider. See [Terraform provider](docs/terraform-provider.md), the [Terraform registry](https://registry.terraform.io/providers/glincker/levelrail/latest) and the [OpenTofu registry](https://search.opentofu.org/provider/glincker/levelrail/latest).
- YAML platform as code (experimental). See [Platform as code](docs/platform-as-code.md).
- CI pipelines. See [Pipelines](docs/pipelines.md).
- 11 per-app integrations: Sentry, PostHog, GlitchTip, OneUptime, Plausible, Datadog, Axiom, Better Stack, LogSnag, Bugsnag and New Relic. See [Alerts](docs/alerts.md).
- Signed plugins for notification channels. See [Plugins](docs/plugins.md).
- 259 MCP tools for coding agents. See [MCP](docs/mcp.md) and [Tool surface](docs/mcp-tool-surface.md).
- A mail server template with mailboxes and DNS records (experimental). See [Mail template](docs/mail-template.md).
</details>

All features, with maturity labels: [docs/features.md](docs/features.md).

## Built for coding agents

259 [MCP tools](docs/mcp.md), scoped to the token's abilities, confirm-gated for writes and audited. Add the skill with `npx skills add https://github.com/glincker/levelrail --skill levelrail`, then ask your agent to deploy your repo. To install with an agent, paste this into Claude Code, Cursor or any agent that can run shell commands on your server:

```text
Install Levelrail on this server: run `sudo sh install.sh` (download and verify it first, see [GitHub release](https://github.com/glincker/levelrail/releases/latest)).
Open the setup link it prints and tell me, because I choose the password myself.
Then run `levelrail-cli doctor` and `levelrail-cli status` and report anything that fails.
Do not write any token or password to a file or into this chat.
```

## Production ready, with receipts

| Claim | Evidence |
| --- | --- |
| Every feature labelled stable or beta | [Feature status](docs/feature-status.md) |
| Survives failures | [Resilience](docs/resilience.md) |
| Measured, not promised | [Benchmarks](docs/benchmarks.md) |
| Tested against real containers | [CI](.github/workflows/ci.yml) and [`test/e2e`](test/e2e) |
| Signed releases | [Verify them](docs/installing.md#verifying-release-binaries) |
| Honest about gaps | [Known limits](docs/known-limits.md) |

## What sets Levelrail apart

Each claim links to the page that backs it. The status column follows [Feature status](docs/feature-status.md).

| What you get | Status | Evidence |
| --- | --- | --- |
| A control plane that idles at 223 MB of RAM (1 vCPU Ampere A1 VM, measured 2026-11-18), in one Go binary | measured | [Performance](docs/performance.md), [Benchmarks](docs/benchmarks.md) |
| Sleep when idle with measured savings: about 1.2 s to wake (2 vCPU host, nginx class images), cached pages answer while asleep | stable, per app | [Sleep when idle](docs/sleep-when-idle.md) |
| A built-in Cloudflare Tunnel, so you can publish with no open inbound port | off until you save a token | [Cloudflare Tunnel](docs/cloudflare-tunnel.md) |
| `git push` to your own server over HTTPS, no provider, webhook or SSH key (GitHub webhook deploys are stable) | beta | [Deploy with git push](docs/git-push-deploy.md) |
| Pinned-image rollback, readiness-gated rollouts and automatic rollback on a post-deploy watch | stable (latency signal beta) | [Deploy safety](docs/deploy-safety.md) |
| Backups that are verified, with restore drills into a scratch resource | Postgres stable, other engines beta | [Prove your backups work](docs/prove-your-backups-work.md), [Backups and storage](docs/backups-and-storage.md) |
| A hash-chained audit log you can verify, filter and export | on by default | [Audit log](docs/audit-log.md) |
| A node agent that dials out to the control plane over mTLS, so managed nodes need no inbound ports | multi-node beta | [Architecture](docs/architecture.md), [Multi-node](docs/multi-node.md) |
| An MCP server with ability-scoped tools and confirm-gated writes, never in the reconcile path | beta | [MCP](docs/mcp.md), [Tool surface](docs/mcp-tool-surface.md) |

Moving from another platform: [Migrate to Levelrail](docs/migrate-to-levelrail.md). Architecture notes: [Comparison](docs/comparison.md).

## Questions people ask

### What is Levelrail?

An open source (Apache 2.0) self-hosted PaaS in one Go binary. You push to git and it builds, deploys, serves HTTPS, rolls back and runs your databases on servers you own.

### Is it an alternative to Coolify, Dokku or Dokploy?

They solve the same problem: deploying apps to your own servers. Levelrail is one Go binary whose control plane idles at 223 MB (1 vCPU Ampere A1 VM, measured 2026-11-18), and it comes with databases (backups and branches), preview environments, a multi-node agent (beta) and an MCP server. Side by side: [Coolify](docs/coolify-alternative.md), [Dokku](docs/dokku-alternative.md), [Dokploy](docs/dokploy-alternative.md).

### Can it replace Heroku, Vercel, Netlify or Railway?

For git push deploys, previews, HTTPS, rollbacks and databases on your own servers, yes. See the [Heroku](docs/heroku-alternative.md), [Vercel](docs/vercel-alternative.md), [Netlify](docs/netlify-alternative.md) and [Railway](docs/railway-alternative.md) pages, and [Migrate to Levelrail](docs/migrate-to-levelrail.md).

### What does it run on?

Linux (amd64 or arm64, systemd), using Docker or Podman for containers. A small VPS or a homelab box is enough for a single server.

### Can idle apps free up memory?

Yes. Turn on [Sleep when idle](docs/sleep-when-idle.md) for an app and it stops after a quiet period, then wakes on the next request.

### Can I use it without opening a port?

Yes. Paste a token into the built-in [Cloudflare Tunnel](docs/cloudflare-tunnel.md) and visitors reach you through your Cloudflare account.

### Does it work with Kubernetes and the cloud?

It can use existing Kubernetes clusters as deploy targets (experimental) and create nodes on cloud accounts you already have. [Feature status](docs/feature-status.md) shows where each feature stands.

## Community

[Discussions](https://github.com/glincker/levelrail/discussions) &middot; [Issues](https://github.com/glincker/levelrail/issues) &middot; [Discord](https://discord.gg/Ar5pcaZB99) &middot; [support@levelrail.com](mailto:support@levelrail.com) &middot; [Security policy](.github/SECURITY.md)

If Levelrail saves you a weekend, a [star](https://github.com/glincker/levelrail) helps other self-hosters find it.

## Star history

<a href="https://star-history.com/#glincker/levelrail&Date"><picture><source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=glincker/levelrail&type=Date&theme=dark"><img alt="Star history chart for glincker/levelrail" src="https://api.star-history.com/svg?repos=glincker/levelrail&type=Date" width="640"></picture></a>

## Contributors

<a href="https://github.com/glincker/levelrail/graphs/contributors"><img alt="Levelrail contributors" src="https://contrib.rocks/image?repo=glincker/levelrail"></a>

## License

Apache 2.0, see [LICENSE](LICENSE). Levelrail is built and maintained by [GLINR Studios](https://glinr.com) (Gagan Singh, aka GDS K S), who also make [theSVG](https://thesvg.org). Contributions are welcome, see [CONTRIBUTING](.github/CONTRIBUTING.md). The Levelrail name and logos are trademarks of GLINR Studios, and anything built on the code must keep the [NOTICE](NOTICE) and credit Levelrail, see [TRADEMARK.md](TRADEMARK.md).

