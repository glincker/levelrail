---
title: "Install the Levelrail CLI"
sidebarTitle: "Install the CLI"
description: "Install levelrail-cli on macOS, Linux or Windows, or run it from npm, and choose an install channel to control a server from your laptop."
"og:url": "https://docs.levelrail.com/install-the-cli"
---

The CLI controls a running Levelrail server from your own machine.

## Installing just the CLI

`levelrail-cli` is a separate, small client binary for your own laptop or a CI runner, the same shape as `aws` or `gh`: install it locally, point it at a running instance, authenticate over the network, no SSH key and no inbound port on the server. The dashboard prints these same steps under **Settings, CLI access**, with a copy button on each command.

<img src="/assets/screenshots/cli-access-light.png" alt="Levelrail CLI access page with install, point-at-server, and device login steps" className="block dark:hidden" />
<img src="/assets/screenshots/cli-access.png" alt="Levelrail CLI access page with install, point-at-server, and device login steps" className="hidden dark:block" />

<Steps>
<Step title="Install the binary">
<Tabs>
<Tab title="Linux">
```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install-cli.sh
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/checksums.txt
grep ' install-cli.sh$' checksums.txt | sha256sum -c -  # macOS: shasum -a 256 -c -
sh install-cli.sh
```

Detects amd64 or arm64, verifies the release checksum (and its cosign signature, if `cosign` is installed) the same way `install.sh` does, and installs to `~/.local/bin`, no root needed. For a system-wide install, run with `sudo`: root installs to `/usr/local/bin`.
</Tab>
<Tab title="macOS">
```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install-cli.sh
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/checksums.txt
grep ' install-cli.sh$' checksums.txt | sha256sum -c -  # macOS: shasum -a 256 -c -
sh install-cli.sh
```

Works on Intel and Apple silicon, with the same checksum and signature checks. It installs to `~/.local/bin` (or `/usr/local/bin` with `sudo`). The installer never edits your shell profile on its own: if the folder is not on your `PATH` it prints the exact line for your shell (`~/.zshrc` for zsh, `~/.bash_profile` for bash, `~/.config/fish/config.fish` for fish). Set `LEVELRAIL_MODIFY_PATH=1` to have it append that line for you:

```bash
curl -fsSL https://github.com/glincker/levelrail/releases/latest/download/install-cli.sh | LEVELRAIL_MODIFY_PATH=1 sh
```
</Tab>
<Tab title="Homebrew">
```bash
brew install levelrail
```

Installs the CLI and shell completions on macOS or Linux.
</Tab>
<Tab title="npm">
```bash
npm install -g levelrail-cli
```

Pulls the binary for your platform (Linux, macOS or Windows, amd64 or arm64) as an optional dependency. Check it with `levelrail-cli help`. This installs the CLI client only, never the server. See [Use the CLI from npm](#use-the-cli-from-npm).
</Tab>
<Tab title="Windows">
```powershell
irm https://github.com/glincker/levelrail/releases/latest/download/install-cli.ps1 | iex
```

Run it in PowerShell, no administrator rights needed. It installs `levelrail-cli.exe` to `%LOCALAPPDATA%\Levelrail\bin`, verifies the SHA-256 checksum (and the cosign signature if `cosign` is installed), and adds that folder to your user `PATH`, so open a new terminal after it finishes. Pin a version with `$env:LEVELRAIL_VERSION = "v0.3.0"` before the command. To remove it, save the script and run `.\install-cli.ps1 -Uninstall`. Prefer WSL? The Linux command works there too.
</Tab>
</Tabs>

If `levelrail-cli` is not found afterwards, the install folder is not on your `PATH` yet: open a new terminal, or add the folder yourself.
</Step>
<Step title="Point it at your instance">
```bash
export APP_API_URL=https://your-dashboard-domain
```
</Step>
<Step title="Log in">
<Tabs>
<Tab title="Pairing code (a person, fastest)">
```bash
levelrail-cli login --api-url https://your-dashboard-domain --code ABCD-EF23
```

Open the dashboard home, press **Show my command** on the **Connect your CLI** card and paste the line it prints. The code is single use, expires in minutes, and is issued only to a signed-in dashboard session, so it needs no password and no new-device approval. It works over plain HTTP. A password sign-in from a new device (`levelrail-cli login --api-url ...`) prints the dashboard page to approve it on and a two digit number to type there, and opens the page when a desktop browser is available.
</Tab>
<Tab title="Device login (a person)">
```bash
levelrail-cli auth login --device
```

Prints a short code and opens a browser approval page on the control plane, the same model `gh auth login` and `aws sso login` use. Approving a code requires an already-authenticated dashboard session, so it inherits that account's two-factor or passkey requirement. Nothing extra to configure.
</Tab>
<Tab title="API token (CI or scripts)">
Mint an [API token](/getting-started#use-the-cli-from-your-laptop), then pass `--api-token` or set `APP_API_TOKEN`. This skips the device flow entirely.
</Tab>
</Tabs>
</Step>
</Steps>

See the [CLI reference](/cli-reference) for every command.

### Other ways to install the CLI

| Method | Command |
| --- | --- |
| Homebrew (macOS and Linux) | `brew install levelrail` ([formula page](https://formulae.brew.sh/formula/levelrail)) |
| Scoop and winget (Windows) | See [Install on Windows and Linux](#install-on-windows-and-linux). Use the PowerShell installer above until then. |
| npm, yarn or pnpm | `npx levelrail-cli <command>` or `npm install --global levelrail-cli` ([details](#use-the-cli-from-npm)) |
| Go | `go install github.com/glincker/levelrail/cmd/levelrail-cli@latest` |
| Direct download | Pick `levelrail-cli-<os>-<arch>` (`linux`, `darwin`, or `windows`; `amd64` or `arm64`) from the [releases page](https://github.com/glincker/levelrail/releases). Windows files end in `.exe`. |

Every release asset is listed in `checksums.txt`, which is signed with cosign and has a build provenance attestation. Windows binaries are published from the release after `v0.2.0-beta.15`; before that, run the install script from WSL.

### Install on Windows and Linux

These package manager installs are available from the first release that runs the package workflow, and not before. Until then, use the install scripts above.

Windows with Scoop:

```powershell
scoop bucket add glincker https://github.com/glincker/scoop-bucket
scoop install levelrail-cli
```

Windows with winget:

```powershell
winget install Glincker.LevelrailCli
```

Debian and Ubuntu (replace `amd64` with `arm64` where needed):

```bash
sudo dpkg -i levelrail-cli-linux-amd64.deb
```

Fedora and RHEL:

```bash
sudo rpm -i levelrail-cli-linux-amd64.rpm
```

The `.deb` and `.rpm` files are attached to the release page next to `package-checksums.txt`, which lists their SHA-256 sums.

### Use the CLI from npm

The CLI is published on npm as [`levelrail-cli`](https://www.npmjs.com/package/levelrail-cli). It installs only the client. The server needs Linux, systemd and root and is installed with `install.sh`.

```bash
npx levelrail-cli apps list              # run once, no install
npm install --global levelrail-cli       # keep it on your PATH
npx levelrail-cli@0.9.4 --help           # pin a version (CI and reproducible builds)
```

yarn and pnpm use the same registry: `yarn dlx levelrail-cli` and `pnpm dlx levelrail-cli`.

- Platforms: Linux, macOS and Windows, on amd64 and arm64. The launcher package pulls the matching `levelrail-cli-<os>-<arch>` package as an optional dependency. There is no install script.
- Provenance: packages are published from the release workflow with npm trusted publishing. Check them with `npm audit signatures` in a project that depends on `levelrail-cli`.
- Pin the version to your server's version in CI so the client and the control plane stay in step.

## Install channels

Every channel below is published by the release workflow, so it follows each release without manual steps.

| Channel | Command | Where it updates from |
| --- | --- | --- |
| GitHub Releases | `gh release download <tag> --repo glincker/levelrail` | Every release tag, with `checksums.txt`, cosign signatures and build provenance |
| GHCR | `docker pull ghcr.io/glincker/levelrail` (also `levelrail-agent`) | Every release tag, multi-arch, cosign signed |
| Docker Hub | `docker pull levelrail/levelrail` (also `levelrail-agent`) | Mirror of the GHCR image with the same digest |
| npm (CLI) | `npm install --global levelrail-cli` | Every release, published with provenance |
| npm (MCP server) | `npx levelrail-mcp` | Releases that change the MCP server |
| MCP Registry | `io.github.glincker/levelrail` | Stable releases of the MCP server |
| Homebrew | `brew install levelrail` (the CLI, from homebrew-core) and `brew install glincker/tap/levelrail-agent` (the macOS agent) | homebrew-core for the CLI, the `glincker/homebrew-tap` formula for the agent |
| Scoop (Windows) | `scoop bucket add glincker https://github.com/glincker/scoop-bucket` then `scoop install levelrail-cli` | The `glincker/scoop-bucket` manifest, updated on each stable release |
| AUR and Nix files | `gh release download <tag> --repo glincker/levelrail --pattern 'levelrail-cli*'` | A `PKGBUILD` and a `flake.nix` attached to each release, to copy into your own package |
| Terraform and OpenTofu provider | `source = "registry.terraform.io/glincker/levelrail"` | The `glincker/terraform-provider-levelrail` mirror, tagged when the provider changes |

## Next steps

<CardGroup cols={2}>
  <Card title="Install on a server" href="/installing">
    Requirements and install.sh.
  </Card>
  <Card title="Special setups" href="/install-scenarios">
    Existing proxy, small servers and preflight checks.
  </Card>
  <Card title="Upgrade and uninstall" href="/upgrade-and-uninstall">
    Upgrade safely, roll back or remove.
  </Card>
</CardGroup>
