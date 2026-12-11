---
title: "Installing Levelrail"
icon: "/assets/icons/download-simple.svg"
sidebarTitle: "Install on a server"
description: Requirements, then every supported way to get the Levelrail control plane running on Linux with install.sh, Docker, or source build.
"og:image": "https://docs.levelrail.com/public/og/installing.png"
"twitter:image": "https://docs.levelrail.com/public/og/installing.png"
"og:url": "https://docs.levelrail.com/installing"
---

<div className="flex flex-wrap items-center gap-2 not-prose"><span className="inline-flex h-9 w-9 items-center justify-center rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/ubuntu/default.svg" alt="Ubuntu" title="Ubuntu" width="24" height="24" /></span><span className="inline-flex h-9 w-9 items-center justify-center rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/debian/default.svg" alt="Debian" title="Debian" width="24" height="24" /></span><span className="inline-flex h-9 w-9 items-center justify-center rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" title="Docker" width="24" height="24" /></span></div>

Get Levelrail running on a Linux server, then open the dashboard. The shortest path, on the server:

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/checksums.txt
sha256sum --ignore-missing -c checksums.txt && sudo sh install.sh
```

Check [Requirements](#requirements) first, and keep port 8080 closed to the internet.

Outcome: the Levelrail control plane runs as a service on your Linux host and the dashboard answers.

<Note>
Before you start: a Linux server (`amd64` or `arm64`) with systemd and root access, 1 vCPU, 1 GB RAM and 10 GB of disk, ports 80 and 443 free, and port 8080 closed to the internet. A domain is optional. See [What you need](/what-you-need) and [Requirements](#requirements). Short path with a first app: [Getting started](/getting-started).
</Note>

## Choose an install path

How to get the Levelrail control plane (`levelrail`) running on a Linux host, confirm it works, and upgrade or remove it later. The node agent is `levelrail-agent`, and `levelrail-cli` is the client. All three are static Go binaries.

Want only the CLI, to control an instance from your laptop? Jump to [Installing just the CLI](/install-the-cli#installing-just-the-cli). `install.sh` sets up the server, not a remote client.

<CardGroup cols={3}>
<Card title="install.sh" href="#option-1-installsh-recommended">

**Recommended.** One command provisions Docker, a systemd unit, and the control plane on a real Linux server.

</Card>
<Card title="Docker" href="#option-2-docker">

Already running everything else as containers? Pull the published images instead.

</Card>
<Card title="Build from source" href="#option-3-build-from-source">

For contributors, unreleased commits, or trying Levelrail locally without a server.

</Card>
</CardGroup>

## Every way to install

<a id="install-server"></a>

### Server on Linux

<div className="not-prose"><span className="inline-flex gap-1 rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/linux/default.svg" alt="Linux" title="Linux" width="20" height="20" /></span></div>

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh && sudo sh install.sh
```

[install.sh](https://github.com/glincker/levelrail/releases/latest/download/install.sh), [checksums.txt](https://github.com/glincker/levelrail/releases/latest/download/checksums.txt)

<a id="install-docker"></a>

### Docker images

<div className="not-prose"><span className="inline-flex gap-1 rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" title="Docker" width="20" height="20" /></span></div>

```bash
docker pull ghcr.io/glincker/levelrail:latest
```

[GHCR](https://github.com/glincker/levelrail/pkgs/container/levelrail), [Docker Hub](https://hub.docker.com/r/levelrail/levelrail) (`levelrail/levelrail`), agent image `levelrail-agent`. Run command: [Docker](/docker)

<a id="install-cli-sh"></a>

### CLI script for macOS and Linux

<div className="not-prose"><span className="inline-flex gap-1 rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/light.svg" alt="macOS" title="macOS" width="20" height="20" /> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/linux/default.svg" alt="Linux" title="Linux" width="20" height="20" /></span></div>

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install-cli.sh && sh install-cli.sh
```

[install-cli.sh](https://github.com/glincker/levelrail/releases/latest/download/install-cli.sh), [levelrail-cli-darwin-arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-darwin-arm64), [levelrail-cli-darwin-amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-darwin-amd64), [levelrail-cli-linux-amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-linux-amd64), [levelrail-cli-linux-arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-linux-arm64)

<a id="install-cli-windows"></a>

### CLI script for Windows

<div className="not-prose"><span className="inline-flex gap-1 rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/windows/default.svg" alt="Windows" title="Windows" width="20" height="20" /></span></div>

```powershell
irm https://github.com/glincker/levelrail/releases/latest/download/install-cli.ps1 | iex
```

[install-cli.ps1](https://github.com/glincker/levelrail/releases/latest/download/install-cli.ps1), [levelrail-cli-windows-amd64.exe](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-windows-amd64.exe), [levelrail-cli-windows-arm64.exe](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-windows-arm64.exe)

<a id="install-homebrew"></a>

### Homebrew (CLI)

<div className="not-prose"><span className="inline-flex gap-1 rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/homebrew/default.svg" alt="Homebrew" title="Homebrew" width="20" height="20" /></span></div>

```bash
brew install levelrail
```

[homebrew-core formula](https://formulae.brew.sh/formula/levelrail). Node agent on macOS: `brew install glincker/tap/levelrail-agent` ([tap](https://github.com/glincker/homebrew-tap))

<a id="install-npm"></a>

### npm (CLI)

<div className="not-prose"><span className="inline-flex gap-1 rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/npm/default.svg" alt="npm" title="npm" width="20" height="20" /></span></div>

```bash
npm install --global levelrail-cli
```

[levelrail-cli](https://www.npmjs.com/package/levelrail-cli)

<a id="install-scoop"></a>

### Scoop (CLI)

<div className="not-prose"><span className="inline-flex gap-1 rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/windows/default.svg" alt="Windows" title="Windows" width="20" height="20" /></span></div>

```powershell
scoop bucket add glincker https://github.com/glincker/scoop-bucket; scoop install levelrail-cli
```

[bucket](https://github.com/glincker/scoop-bucket)

<a id="install-debian"></a>

### Debian and Ubuntu package (node agent)

<div className="not-prose"><span className="inline-flex gap-1 rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/debian/default.svg" alt="Debian" title="Debian" width="20" height="20" /></span></div>

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-amd64.deb && sudo dpkg -i levelrail-agent-linux-amd64.deb
```

[levelrail-agent-linux-amd64.deb](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-amd64.deb), [levelrail-agent-linux-arm64.deb](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-arm64.deb)

<a id="install-fedora"></a>

### Fedora and RHEL package (node agent)

<div className="not-prose"><span className="inline-flex gap-1 rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/fedora/default.svg" alt="Fedora" title="Fedora" width="20" height="20" /></span></div>

```bash
sudo rpm -i https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-amd64.rpm
```

[levelrail-agent-linux-amd64.rpm](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-amd64.rpm), [levelrail-agent-linux-arm64.rpm](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-arm64.rpm)

<a id="install-arch"></a>

### Arch Linux PKGBUILD (CLI)

<div className="not-prose"><span className="inline-flex gap-1 rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/archlinux/default.svg" alt="Arch Linux" title="Arch Linux" width="20" height="20" /></span></div>

```bash
curl -fsSL -o PKGBUILD https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-bin.PKGBUILD && makepkg -si
```

[levelrail-cli-bin.PKGBUILD](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-bin.PKGBUILD)

<a id="install-nix"></a>

### Nix flake (CLI)

<div className="not-prose"><span className="inline-flex gap-1 rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/nixos/default.svg" alt="Nix" title="Nix" width="20" height="20" /></span></div>

```bash
mkdir levelrail-cli && cd levelrail-cli && curl -fsSL -o flake.nix https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli.flake.nix && nix --extra-experimental-features 'nix-command flakes' profile install path:.
```

[levelrail-cli.flake.nix](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli.flake.nix)

<a id="install-desktop"></a>

### Desktop app for Apple silicon Macs

<div className="not-prose"><span className="inline-flex gap-1 rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/light.svg" alt="macOS" title="macOS" width="20" height="20" /></span></div>

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/download/desktop/v0.1.0/Levelrail_0.1.0_arm64.dmg && open Levelrail_0.1.0_arm64.dmg
```

[Levelrail_0.1.0_arm64.dmg](https://github.com/glincker/levelrail/releases/download/desktop/v0.1.0/Levelrail_0.1.0_arm64.dmg)

## Requirements

Confirm these before you provision a server.

| Item | Requirement |
| --- | --- |
| OS | Linux, `amd64` or `arm64`, with systemd. Tested in CI on Ubuntu 24.04 and Debian 12; other distros should work but are untested. Windows and non-Linux nodes are not supported. |
| Docker | 24 or newer. `install.sh` installs it via `get.docker.com` if it is missing. An existing Podman is accepted as best-effort with `--runtime podman`, see [Container runtimes](/container-runtimes). |
| Access | Root, plus `curl`. |
| Ports (control-plane node) | `80/tcp` and `443/tcp` inbound from the internet. Port 80 is required for Let's Encrypt HTTP-01. Optionally `443/udp` for HTTP/3. The dashboard listens on `8080/tcp` over plain HTTP: do not open it to the internet, see [Dashboard port 8080](#dashboard-port-8080). |
| Ports (agent-only nodes) | None. The agent dials out and the control plane never initiates a connection. See [Multi-node](/multi-node). |
| Starting size | 1 vCPU, 1 GB RAM, 10 GB disk boots Docker and the control plane. 2 vCPU, 2 GB RAM, 20 GB disk is more comfortable once builds and apps run. |

<Note>
No official minimum has been benchmarked or published (see the [roadmap](/roadmap)). The sizes above are a starting point, not a hard requirement. The control plane itself checks no minimum.
</Note>

**What `install.sh` preflight checks:** root, architecture, OS, systemd, `curl`, Docker version, RAM, free disk and ports 80/443/8080. It stops on a failed check unless you pass `--force`. RAM below 1 GB only warns (`LEVELRAIL_MIN_RAM_MB`); free disk below 10 GB on the data directory's filesystem fails (`LEVELRAIL_MIN_DISK_GB`).

**After install:** `levelrail-cli doctor` (`GET /api/v1/system/doctor`) checks Docker reachability, free disk (warns below 1 GiB by default), data-directory writability, and that ports 80/443 are free to bind. It checks no memory or CPU floor. If a port is blocked, see [Domains and ingress: firewall](/domains-and-ingress#firewall-ports-80-and-443).

### Dashboard port 8080

Right after the install, the dashboard answers on port 8080 over plain HTTP, on every interface. Treat it as an admin-only port.

- **What the installer opens.** Nothing, unless you set `LEVELRAIL_CONFIGURE_UFW=1`. Then it allows SSH, 80/tcp, 443/tcp and 443/udp in ufw. It does not open 8080, so under ufw the direct address times out until you open the port yourself.
- **Recommended: an SSH tunnel.** It works with only SSH, 80 and 443 open, and exposes nothing else. The installer prints the same command.

  ```bash
  ssh -L 8080:127.0.0.1:8080 <user>@<server-ip>
  ```

  Leave it running and open `http://localhost:8080/login#setup=<token>`.
- **Alternative: open 8080 to your own IP only.** Add one inbound rule in the cloud firewall or security group (and in the host firewall if one is active) with your address as the source. Remove it once HTTPS is on. Per-provider steps are in [Install on a cloud VM](/install-on-cloud#firewall-ports).
- **After HTTPS is on.** Once the dashboard URL is `https://`, sign-in over plain HTTP is refused, including `levelrail-cli login --code`. Use the https address from then on and close 8080.
- **If 8080 was taken,** the installer picks the next free port and prints it. Use the port from your output everywhere this page says 8080.

## Option 1: install.sh (recommended)

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/checksums.txt
grep ' install.sh$' checksums.txt | sha256sum -c -  # macOS: shasum -a 256 -c -
sudo sh install.sh
```

The script:

- Runs the preflight table and stops on a failed check (`--force` continues anyway).
- Installs Docker via `get.docker.com` if missing.
- Downloads the newest release for `linux/amd64` or `linux/arm64` and verifies its SHA-256 checksum.
- Installs `levelrail-cli` to `/usr/local/bin` from the same release (skip with `LEVELRAIL_INSTALL_CLI=0`).
- Writes a `levelrail.service` systemd unit, starts it, and waits for `GET /healthz`.
- Checks that ports 80 and 443 answer on the server's public IP, and prints the `ufw`/`firewalld` commands to open them if not.
- Prints the dashboard URL, the one-time **setup token** for the first admin, and a reminder to back up `<data dir>/master.key`.

<Warning>
If something already holds port 80 or 443 (a reverse proxy, another PaaS), the installer switches to coexist mode by itself and moves Levelrail's ingress to 8088 and 8443. Let's Encrypt and visitors then cannot reach Levelrail directly on 80 and 443, so HTTPS issuance does not work until your existing proxy forwards to it. If this server will only run Levelrail, stop the other service first, or pass `--no-coexist` to fail instead. Details: [Server already runs a proxy](/install-scenarios#server-already-runs-a-proxy).
</Warning>

Pass `--profile minimal|standard|suite` to choose how much starts (default `standard`); see [Server profiles](/profiles).

Pass `--domain HOST --email ADDRESS` to turn on HTTPS once the install is healthy. The installer checks that `HOST` resolves to this server and that ports 80 and 443 answer from outside, then enables HTTPS with a Let's Encrypt staging certificate and prints the command that switches to the trusted one. If any check fails it prints what failed and the exact command to run later; the install itself still succeeds, and nothing is retried. When ports 80 and 443 are blocked, it also prints the firewall rules for your cloud provider (the same as `levelrail-cli doctor cloud`).

Pass `--runtime auto|docker|podman|existing` (or set `LEVELRAIL_RUNTIME`) to choose the container runtime (default `auto`); see [Container runtimes](/container-runtimes).

<Accordion title="If the install fails">

| Message | What to do |
| --- | --- |
| `control plane did not become healthy within 60s` | `systemctl status levelrail` and `journalctl -u levelrail -n 100 --no-pager`. Raise the wait with `LEVELRAIL_HEALTH_WAIT` if the first start is slow on a small server. |
| `N preflight check(s) failed. Fix them, or re-run with --force to continue anyway.` | Fix each row marked `fail`, or re-run with `--force`. |
| `could not list releases from GitHub. Set LEVELRAIL_VERSION=vX.Y.Z to pin one.` | Check outbound HTTPS from the server, or pin a release. |
| `download failed: ...` | The release may not ship a binary for your architecture. Pin another release with `LEVELRAIL_VERSION`. |
| `checksum mismatch for ...` | Run the installer again. Do not skip verification to get past this. |

</Accordion>

<Note>
A missing `checksums.txt` is a hard failure unless you set `LEVELRAIL_SKIP_CHECKSUM=1`. The installer picks the newest stable release; choose explicitly with `LEVELRAIL_CHANNEL=stable|beta`. A release with no binary for your architecture is skipped with a warning. Some providers never route a server's own public IP back to itself, so treat a failed reachability test as a hint, not proof.
</Note>

### First sign-in

<Steps>
<Step title="Open the setup link">
Open one of the `http://<ip>:8080/login#setup=<token>` links from the install summary. The summary prints the token and these links only in an interactive terminal; in cloud-init or CI it points to `setup-token` instead. The public address is printed first, then private addresses. Container bridge addresses are hidden. If the server is behind NAT (typical at home), the summary says so: forward ports 80 and 443 to its local address, or use a [Cloudflare Tunnel](/cloudflare-tunnel).

Use the dashboard port from your own output (see [Dashboard port 8080](#dashboard-port-8080)).
</Step>
<Step title="Create the admin account">
After you create the admin account, the first-run screen opens: enable HTTPS in one click, then deploy your first app.
</Step>
<Step title="Enable HTTPS">
The dashboard shows a "connection is not encrypted" banner until you enable HTTPS. Once you have an `https://` **dashboard URL**, sign-in over plain HTTP is refused, so switch to the https address right after. The certificate contact email defaults to your admin account email; change it if you want notices elsewhere.

<Tabs>
<Tab title="Dashboard">
Open the Domains page and click **Enable HTTPS** (the email field is prefilled from your admin account). It issues a Let's Encrypt certificate for `<dashed-ip>.sslip.io`, no DNS needed. That hostname is a test address: it works only while your resolver answers for sslip.io, so use your own domain for production. See [Domains and ingress](/domains-and-ingress#zero-dns-setup-sslipio-hostnames-and-one-click-https).
</Tab>
<Tab title="CLI">
```bash
levelrail-cli settings ingress https enable
```

Add `--email you@yourdomain.com` to use a different contact. If the certificate does not issue because the address does not reach this server yet, fix that and run `levelrail-cli settings ingress https status` to re-check.
</Tab>
<Tab title="Own domain">
Set a primary domain plus ACME on the Domains page.
</Tab>
</Tabs>
</Step>
</Steps>

<Tip>
**Pick a dashboard-only subdomain, not an app's own domain**, such as `console.example.com` or `panel.example.com`. Reusing a domain an app already serves breaks whichever one loses the conflict, silently. See [Domains and ingress](/domains-and-ingress#the-dashboards-own-domain).
</Tip>

<Accordion title="Lost the setup token or the dashboard port?">

Print the token again on the server. The dashboard port is also in the unit file:

```bash
sudo APP_DATA_DIR=/var/lib/levelrail-data levelrail setup-token
systemctl cat levelrail | grep APP_HTTP_ADDR
```

</Accordion>

<Accordion title="Create the admin without the setup token">

Set `APP_ADMIN_USERNAME` and `APP_ADMIN_PASSWORD` in the unit (via `sudo systemctl edit levelrail`) before the first start.

</Accordion>

<Accordion title="The https URL broke and I am locked out">

Allow plain HTTP sign-in temporarily. Run `sudo systemctl edit levelrail`, add the lines below, then restart:

```ini
[Service]
Environment=APP_ALLOW_INSECURE_LOGIN=true
```

</Accordion>

AI chat, AI models, the [load balancer](/load-balancing), [platform as code](/platform-as-code) and Cloudflare Tunnel are hidden until you opt in with `APP_EXPERIMENTAL`, see [experimental features](/experimental-features).

### Verifying release binaries

Each release publishes `checksums.txt` (SHA-256 of every CLI, agent and control plane binary), a keyless [cosign](https://docs.sigstore.dev/cosign/overview/) signature bundle for it (`checksums.txt.sigstore.json`), and a GitHub build provenance attestation for the binaries. Releases cut before signing was added carry no bundle.

`install.sh` always verifies the SHA-256 checksum and refuses to install on a mismatch. It also verifies the signature when `cosign` is installed and the release ships a bundle.

| `APP_INSTALL_VERIFY` | Behavior |
| --- | --- |
| `auto` (default) | Verify the signature when cosign is installed and a bundle exists |
| `require` | Abort unless the signature verifies (no cosign, no bundle, or a bad signature all abort) |
| `off` | Skip only the signature step. The checksum is still verified |

**Signed releases only, once verified.** The first time a release signature verifies on a host (by `install.sh`, `levelrail self-upgrade`, or the dashboard upgrade), a root-owned marker is written to `<data dir>/release-signature.pin`. From then on `auto` behaves like `require`: a release with no signature bundle, or a host that has never been able to load the Sigstore trust data, is refused instead of falling back to checksum only. This closes the downgrade where an attacker who controls a release strips its signature, since `checksums.txt` comes from the same release as the binary. A fresh install, or an install of a release cut before signing, behaves as before until the first signature verifies.

`levelrail self-upgrade` and the dashboard upgrade verify the signature inside the server and need no `cosign` binary. The server downloads the Sigstore trust data once, in the background, when it starts and when a newer release appears, and keeps it under `<data dir>/sigstore-tuf`. Later checks, including offline ones, use that saved copy. Until the first download succeeds, Settings > Updates shows a plain "retrying automatically" note and an unpinned host falls back to checksum only. Only `install.sh` uses `cosign`, and only when it is present.

Until the pin exists, `levelrail-cli doctor` shows **not signature verified** as a warning, and Settings > Updates notes that the next upgrade verifies the signature and pins the host. There is nothing to install or run: just upgrade.

The escape hatches are explicit and never silent: `APP_INSTALL_VERIFY=off` (or `self-upgrade --verify off`) skips the signature for that one run and prints a warning that it overrides the pin, and `sudo levelrail self-upgrade --unpin-signature` removes the pin (logged) until the next verified signature writes it again.

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/checksums.txt
grep ' install.sh$' checksums.txt | sha256sum -c -  # macOS: shasum -a 256 -c -
sudo APP_INSTALL_VERIFY=require sh install.sh
```

<Accordion title="cosign is installed for you">

When `cosign` is not on `PATH`, `install` and `upgrade` download a pinned cosign release (v3.1.3, `linux/amd64` or `linux/arm64`) from the official sigstore GitHub releases, check it against a SHA-256 pinned inside `install.sh`, and place it at `/usr/local/bin/cosign`. An existing cosign is never touched.

If the download fails (offline host, blocked GitHub, wrong checksum) the installer warns and carries on with checksum-only verification. Opt out with `--no-cosign` or `LEVELRAIL_NO_COSIGN=1`.

To install it on its own, for example to clear the Settings > Updates warning (this subcommand does fail loudly if it cannot install):

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/checksums.txt
grep ' install.sh$' checksums.txt | sha256sum -c -  # macOS: shasum -a 256 -c -
sudo sh install.sh install-cosign
```

</Accordion>

<Accordion title="Verify a download by hand">

```bash
V=<version>   # the release tag, for example the newest one on the releases page
BASE=https://github.com/glincker/levelrail/releases/download/$V
curl -fsSLO $BASE/checksums.txt -O $BASE/checksums.txt.sigstore.json -O $BASE/levelrail-linux-amd64

cosign verify-blob --bundle checksums.txt.sigstore.json \
  --certificate-identity-regexp 'https://github.com/glincker/levelrail/\.github/workflows/release\.yml@.*' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  checksums.txt

sha256sum --check --ignore-missing checksums.txt

gh attestation verify levelrail-linux-amd64 --repo glincker/levelrail
```

</Accordion>

## Option 2: Docker

Already running everything else as containers? See [Docker](/docker) for `docker run` and `docker-compose.yml` examples.

Images (both `linux/amd64` and `linux/arm64`, multi-arch):

- `ghcr.io/glincker/levelrail` and `docker.io/levelrail/levelrail` (control plane)
- `ghcr.io/glincker/levelrail-agent` and `docker.io/levelrail/levelrail-agent` (node agent)

Both registries carry the same digest and the same tags once the maintainers enable the Docker Hub mirror, so check the release notes if a Docker Hub pull is missing.

| Release | Image tags, the same on every registry |
| --- | --- |
| Stable (git tag `vX.Y.Z`) | `X.Y.Z` and `latest` |
| Prerelease (git tag `vX.Y.Z-rc.N`) | `X.Y.Z-rc.N` and `beta` |
| Manual build of `main` | `edge` |

Image tags carry no `v`; git and GitHub release tags keep it. Releases up to 1.6.2 also have older tag forms, which stay published. `:X` and `:X.Y` stay at 1.6.2 and no longer move, so pin `:X.Y.Z` or use `:latest`.

<Tip>
`install.sh` remains the recommended path for a real single-node deployment since it also provisions Docker and a systemd unit. The Docker image is for operators who want Levelrail to fit into an existing container-only setup.
</Tip>

### Verifying image signatures

Every image is signed keylessly with [cosign](https://docs.sigstore.dev/cosign/overview/) via GitHub Actions OIDC (no long-lived signing key). Verify a pulled image against this repository's release workflow:

```bash
cosign verify ghcr.io/glincker/levelrail:beta \
  --certificate-identity-regexp 'https://github.com/glincker/levelrail/\.github/workflows/release\.yml@.*' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

Swap in `levelrail-agent` and any tag from the table above.

<Accordion title="Reading SBOM and provenance">

SBOM (SPDX) and provenance (SLSA) are attached as build attestations, not the older `cosign attach-sbom` format, so `cosign download sbom` does not find them. Read them with `docker buildx imagetools inspect`:

```bash
docker buildx imagetools inspect ghcr.io/glincker/levelrail:beta --format '{{ json .SBOM }}'
docker buildx imagetools inspect ghcr.io/glincker/levelrail:beta --format '{{ json .Provenance }}'
```

</Accordion>

## Option 3: build from source

The path for contributors, anyone running an unreleased commit, or trying Levelrail on a laptop without a server. See `.github/CONTRIBUTING.md` in the repository for branch and commit conventions and how to run the tests.

**Requirements:** Go 1.27 or newer, a running Docker daemon, and Node.js with npm only if you build the frontend yourself.

```bash
go build ./cmd/levelrail          # control plane
go build ./cmd/levelrail-agent    # node agent
go build ./cmd/levelrail-cli      # CLI
```

The frontend is a separate Vite project in `web/`, embedded into the control plane binary at build time, so production runs no Node process. See `web/README.md` for the frontend commands.

```bash
cd web
npm install
npm run dev       # Vite dev server
npm run build     # type-check and production build
```

The control plane listens on `:8080` by default. For a throwaway instance on your laptop, see [Run it on your laptop](/local-development).

## Verifying the install

`install.sh` already fails loudly if the control plane is not healthy within 60 seconds (`LEVELRAIL_HEALTH_WAIT`). Re-check at any time:

<Tabs>
<Tab title="Unauthenticated">
```bash
# Health check: the control plane responds
curl -fsS http://127.0.0.1:8080/healthz

# true until the first admin account exists
curl -fsS http://127.0.0.1:8080/api/v1/auth/setup-status

systemctl status levelrail
journalctl -u levelrail -f
```
</Tab>
<Tab title="Authenticated">
Once you have an admin account and an API token (see [Getting started](/getting-started#use-the-cli-from-your-laptop)):

```bash
levelrail-cli version --server   # compare the CLI with the running control plane and latest release
levelrail-cli status    # check Docker reachability and system config
```

`version` without `--server` runs offline. `--server` and `status` call `GET /api/v1/updates` and `GET /api/v1/system/status`. A reply means the control plane is reachable and you are authenticated.
</Tab>
</Tabs>

## Troubleshooting

<AccordionGroup>
<Accordion title="Preflight checks fail and you cannot proceed">

Preflight checks block the install when they find conflicting software or missing resources. See which one failed in the error output.

Likely cause: the server does not meet the minimum requirements (Docker 24 or newer, ports 80/443 free, at least 1 GB RAM and 10 GB free disk).

How to confirm: run `sh install.sh --check` (download and verify it first, see [Installing](/installing)) (no root needed), which is read-only and gives detailed output for each check.

Fix: address the failed check (update Docker, free disk space, stop the process holding the port) and re-run the installer. To skip a check anyway, pass `--force` or set `LEVELRAIL_COEXIST=1` if ports are already taken.

</Accordion>
<Accordion title="The control plane starts but does not answer on the port">

The healthz endpoint may be unreachable even though the process is running.

Likely cause: the port is in use by another process, or the process failed to bind.

How to confirm: run `sudo systemctl status levelrail` and `sudo journalctl -u levelrail -n 50` to see the startup error. Also check `ss -tlnp | grep 8080` (or whatever port you set with `LEVELRAIL_DASHBOARD_PORT`).

Fix: if another process owns the port, either stop it or run the installer again with `LEVELRAIL_DASHBOARD_PORT=<free_port>`. If the unit failed to start, the journal output names the cause (permission denied, address already in use, etc.). Restart with `sudo systemctl restart levelrail` once fixed.

</Accordion>
<Accordion title="The dashboard or CLI says Docker is unreachable">

The control plane cannot connect to the Docker daemon.

Likely cause: Docker is not running, the socket has wrong permissions, or the socket path is not at the default `/var/run/docker.sock`.

How to confirm: run `sudo docker ps` to confirm Docker itself works, or check Settings > General > Docker status in the dashboard. Also try `levelrail-cli status --json` to see the full error.

Fix: start Docker with `sudo systemctl start docker`, check that the socket exists and is owned by root with group `docker` and mode 660 (`ls -l /var/run/docker.sock`), or set `DOCKER_HOST` if the socket is at a non-standard path and re-run the control plane. Do not make the socket world-writable (for example with `chmod 666`): any local user could then control Docker, which is the same as root on the host.

</Accordion>
<Accordion title="The setup link does not work or the token expired">

The one-time token for the initial admin setup is either missing or no longer valid.

Likely cause: the token is single-use and valid for 15 minutes, or the dashboard port changed since install.

How to confirm: check the original install output for the full URL, or check Settings > Updates > Server readiness to see the current dashboard address.

Fix: on the server, run `sudo APP_DATA_DIR=/var/lib/levelrail-data levelrail setup-token` to print a new token, then visit `http://<server>:<port>/login#setup=<token>` with the fresh token.

</Accordion>
<Accordion title="Common errors">

Install failures (`control plane did not become healthy`, `could not list releases`, `checksum mismatch`) are in [If the install fails](#option-1-installsh-recommended).

| Step | Error you see | Fix |
| --- | --- | --- |
| Login | `start device login: ... connection refused` | The CLI points at the wrong address. Run `export APP_API_URL=http://127.0.0.1:<dashboard port>` and try again. |
| Import | `plan import: ... connection refused` | The control plane is not running. Start it with `systemctl start levelrail`. |

</Accordion>
</AccordionGroup>

## More in this guide

<CardGroup cols={2}>
  <Card title="Special setups" href="/install-scenarios">
    Existing proxy, small servers and preflight checks.
  </Card>
  <Card title="Install the CLI" href="/install-the-cli">
    levelrail-cli on your laptop or in CI.
  </Card>
  <Card title="Upgrade and uninstall" href="/upgrade-and-uninstall">
    Upgrade safely, roll back or remove.
  </Card>
</CardGroup>

## Next step

1. [Getting started](/getting-started): sign in, enable HTTPS and deploy your first app.
2. [First backup in 5 minutes](/backups-and-storage#first-backup-in-5-minutes).

## Sections that moved {#sections-that-moved}

Older links to this page still work. Details now live here:

- <span id="after-install-api" /><span id="after-install-cli" /><span id="before-install" /><span id="check-the-server-first" /><span id="common-scenarios" /><span id="optional-environment-variables" /><span id="server-already-runs-a-proxy" /><span id="small-servers-1-to-2-gb-ram" /><span id="where-the-installers-settings-live" />[Special setups](/install-scenarios)
- <span id="api-token-ci-or-scripts" /><span id="device-login-a-person" /><span id="homebrew" /><span id="install-channels" /><span id="install-on-windows-and-linux" /><span id="install-the-binary" /><span id="installing-just-the-cli" /><span id="linux" /><span id="log-in" /><span id="macos" /><span id="npm" /><span id="other-ways-to-install-the-cli" /><span id="pairing-code-a-person-fastest" /><span id="point-it-at-your-instance" /><span id="use-the-cli-from-npm" /><span id="windows" />[Install the CLI](/install-the-cli)
- <span id="check-first-then-upgrade" /><span id="docker" /><span id="installsh" /><span id="manual-binary-swap" /><span id="older-binary-refuses-to-start" /><span id="preview-the-upgrade" /><span id="rolling-back" /><span id="run-the-upgrade" /><span id="uninstalling" /><span id="upgrade-with-automatic-rollback" /><span id="upgrading" /><span id="watching-an-upgrade" />[Upgrade and uninstall](/upgrade-and-uninstall)
