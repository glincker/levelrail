---
title: "Install on small or shared servers"
sidebarTitle: "Special setups"
description: "Preflight checks, common install options, servers that already run a proxy, and small servers with 1 to 2 GB of RAM."
"og:url": "https://docs.levelrail.com/install-scenarios"
---

Use this page if your server is not a plain fresh machine.

### Common scenarios

Download and verify `install.sh` as in [Option 1](/installing#option-1-installsh-recommended), then run the variant you need:

```bash
sudo LEVELRAIL_VERSION=v0.9.0 sh install.sh        # pin a specific release
sudo LEVELRAIL_DATA_DIR=/data/levelrail sh install.sh   # custom data directory
sudo LEVELRAIL_CONFIGURE_UFW=1 sh install.sh       # configure UFW automatically
sudo sh install.sh --force                         # ignore a failed preflight check
```

<Accordion title="Optional environment variables">

| Variable | Default | What it does |
| --- | --- | --- |
| `LEVELRAIL_VERSION` | newest release | Pin a specific release tag |
| `LEVELRAIL_CHANNEL` | stable, else newest pre-release | `stable` or `beta` |
| `LEVELRAIL_INSTALL_DIR` | `/usr/local/bin` | Where the `levelrail` binary is installed |
| `LEVELRAIL_DATA_DIR` | `/var/lib/levelrail-data` | Control plane data directory (SQLite database, master key, setup token, generated `brand.yaml`) |
| `LEVELRAIL_INSTALL_CLI` | `1` | Set to `0` to skip installing `levelrail-cli` to `/usr/local/bin` |
| `LEVELRAIL_BINARY_FILE` | unset | Install a local binary instead of downloading one |
| `LEVELRAIL_CLI_BINARY_FILE` | unset | Install a local `levelrail-cli`. With a local server binary the installer downloads no CLI, so pass the one from the same build |
| `LEVELRAIL_BINARY_URL` | unset | Download the binary from this https URL instead. Needs `LEVELRAIL_BINARY_SHA256` |
| `LEVELRAIL_BINARY_SHA256` | unset | sha256 the `LEVELRAIL_BINARY_URL` download must match |
| `LEVELRAIL_SKIP_CHECKSUM` | unset | Set to `1` to install even when the release publishes no `checksums.txt` (or omits the binary from it) |
| `LEVELRAIL_RELEASE_BASE_URL` | `https://github.com/glincker/levelrail/releases/download` | Download release files from `<base>/<tag>/<asset>` instead. https only, checksums and signatures are still verified. See [Install from mainland China](/install-from-china) |
| `LEVELRAIL_DOCKER_MIRROR` | unset | `Aliyun` or `AzureChinaCloud`, from v0.9.4. Passed to get.docker.com `--mirror` when Docker is installed for you |
| `LEVELRAIL_REGISTRY_MIRROR` | unset | From v0.9.4. Seeds the runtime setting `registry.mirror_prefix`, a prefix for images the control plane pulls (node agent, BuildKit). Change it later without a restart |
| `LEVELRAIL_PUBLIC_IP` | discovered | Public IP used for the reachability test and summary |
| `LEVELRAIL_SKIP_REACHABILITY` | unset | Set to `1` to skip the port 80/443 test |
| `LEVELRAIL_MIN_RAM_MB` / `LEVELRAIL_MIN_DISK_GB` / `LEVELRAIL_MIN_DOCKER_MAJOR` | `1024` / `10` / `24` | Preflight thresholds |
| `LEVELRAIL_HEALTH_WAIT` | `60` | Seconds to wait for the service to become healthy |
| `LEVELRAIL_SOCKET_ACTIVATION` | unset (on for a new install) | systemd holds ports 80/443, so restarting the control plane queues connections instead of refusing them. Set `0` to let the control plane bind the ports itself. On `upgrade`, unset keeps the current mode, `1` switches an existing install over and `0` switches it back. See [Surviving a control plane restart](/domain-routing#surviving-a-control-plane-restart). |
| `LEVELRAIL_CONFIGURE_UFW` | unset (off) | Set to `1` to allow SSH, then 80/443 (and 443/udp for HTTP/3), then enable `ufw` if it was not active. The script never touches your firewall otherwise. |
| `LEVELRAIL_DASHBOARD_PORT` | `8080` | Dashboard/API port. If the default is taken the installer picks the next free port; set this to pin one |
| `LEVELRAIL_HTTP_PORT` / `LEVELRAIL_HTTPS_PORT` | `80` / `443` | Ingress ports. The installer never moves these without consent: Let's Encrypt only validates on 80/443. If either is taken, preflight names the holder and offers [coexist mode](#server-already-runs-a-proxy). Setting both explicitly means no automatic ACME TLS |
| `LEVELRAIL_COEXIST` | unset | `1` (or `--coexist`) runs behind an existing proxy: ingress on 8088/8443, dashboard on loopback. `0` is `--no-coexist` |
| `LEVELRAIL_COEXIST_HTTP_PORT` / `LEVELRAIL_COEXIST_HTTPS_PORT` | `8088` / `8443` | Ingress ports coexist mode uses |
| `APP_PUBLIC_HOST` | unset | Written to the systemd drop-in so the control plane knows its public address |
| `LEVELRAIL_DOMAIN` | unset | Same as `--domain`: prints the exact `levelrail-cli proxy` command, and with an email enables HTTPS |
| `LEVELRAIL_EMAIL` | unset | Same as `--email`: the Let's Encrypt contact for the HTTPS step |
| `APP_INSTALL_VERIFY` | `auto` | `auto`, `require` or `off`. See [Verifying release binaries](/installing#verifying-release-binaries) |
| `LEVELRAIL_NO_COSIGN` | unset | `1` is the same as `--no-cosign` |

</Accordion>

### Check the server first

`install.sh --check` is a read-only readiness report. It changes nothing and runs without root (port owners are then only partly visible).

<Tabs>
<Tab title="Before install">
```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/checksums.txt
grep ' install.sh$' checksums.txt | sha256sum -c -  # macOS: shasum -a 256 -c -
sh install.sh --check --domain apps.example.com
```
</Tab>
<Tab title="After install (CLI)">
```bash
levelrail-cli readiness [--domain D]
```
</Tab>
<Tab title="After install (API)">
`GET /api/v1/system/readiness`, or **Settings > Updates > Server readiness** in the dashboard.
</Tab>
</Tabs>

It reports who holds ports 80 and 443 (Traefik, nginx, Caddy, Apache, HAProxy, a container or a host process), the Docker version and whether the daemon is rootless, whether the Docker API is exposed on the network, free disk, memory, the [host firewall](/host-firewall) (on a host with only iptables rules and no ufw or firewalld, a test run of an older release printed no firewall line, so check `sudo iptables -L INPUT -v -n --line-numbers` yourself, see [Host firewall](/host-firewall)), and whether the domain you give resolves to this server. It ends with the recommended mode, own ports or behind your existing proxy, and the exact command to run next. It exits non-zero when a check fails.

### Server already runs a proxy

After coexist mode, [Migrate on the same server](/migrate-same-server) covers staging your apps and moving ports 80 and 443 to Levelrail with a rollback.

Coolify, Traefik, nginx or Caddy on the same box already hold ports 80 and 443, so a default install would start but never serve or issue certificates. The installer checks this before it changes anything (`ss`, and `docker ps --filter publish=<port>` to name a container and image):

```text
Ports 80 443 are already in use on this server:
  80: container coolify-proxy (image traefik:v3.1)
  443: container coolify-proxy (image traefik:v3.1)
Levelrail can run alongside it: ingress on 8088/8443, dashboard on loopback only, ...
```

If both ports are free nothing changes. If they are taken, the installer switches to **coexist mode** by itself and says so. Pass `--no-coexist` (or `LEVELRAIL_COEXIST=0`) to fail preflight instead.

In coexist mode Levelrail does not own 80 and 443, so the one-click HTTPS on an `sslip.io` address does not work as it does on a fresh server. How certificates are issued then depends on your existing proxy, see [Run behind an existing proxy](/behind-an-existing-proxy).

| Setting | Coexist value |
| --- | --- |
| Ingress HTTP / HTTPS | `8088` / `8443` (override with `--http-port`/`--https-port` or `LEVELRAIL_COEXIST_HTTP_PORT`/`LEVELRAIL_COEXIST_HTTPS_PORT`) |
| Dashboard | `127.0.0.1:<port>`, reachable by SSH tunnel until your proxy fronts it |
| `ufw` | left alone, even with `LEVELRAIL_CONFIGURE_UFW=1` |

The installer never prompts. Pass `--coexist` (or `LEVELRAIL_COEXIST=1`) to choose the mode up front, for example to move a server whose ports are currently free:

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/checksums.txt
grep ' install.sh$' checksums.txt | sha256sum -c -  # macOS: shasum -a 256 -c -
sudo sh install.sh --coexist --domain apps.example.com
```

`--domain` only fills in the next command, which the installer prints at the end:

```bash
levelrail-cli proxy --domain apps.example.com --verify
```

To move an existing install behind a proxy later: `sudo sh install.sh upgrade --coexist`.

Let's Encrypt only validates on 80/443, so certificates for these domains are issued by your existing proxy, not Levelrail. See [Behind an existing proxy](/behind-an-existing-proxy) for the proxy side.

<Accordion title="Where the installer's settings live">

Every address the installer chooses (`APP_HTTP_ADDR`, `APP_INGRESS_HTTP_ADDR`, `APP_INGRESS_HTTPS_ADDR`, and `APP_PUBLIC_HOST` when you set it) is written to a systemd drop-in, `/etc/systemd/system/levelrail.service.d/10-install.conf`, never into the main unit.

- `install.sh upgrade` reads it back and does not rewrite it, so custom ports survive upgrades, including the socket-activation switch that regenerates the main unit.
- Installs made before the drop-in existed are migrated on their next upgrade (ports are read from the old main unit).
- If the main unit no longer matches what the installer would write (hand edits or an older installer), `upgrade` warns and, if it has to regenerate the unit, keeps a copy at `levelrail.service.pre-upgrade`.
- Keep your own overrides in a later-sorting drop-in such as `override.conf` (`systemctl edit levelrail`).

</Accordion>

### Small servers (1 to 2 GB RAM)

A 1 GB or 2 GB VPS installs and runs, but a build can be killed when memory runs out. Three things help.

Add swap. On a host under 2 GB with no swap, the installer asks once whether to create a swap file after the install. It asks only on an interactive terminal. In a piped or scripted install it never asks and creates nothing unless you pass `--swap`. It never touches an existing swap device, swap file or `/etc/fstab` swap line.

```bash
curl -fsSL https://levelrail.com/install.sh | sudo sh -s -- --swap
curl -fsSL https://levelrail.com/install.sh | sudo sh -s -- --no-swap
```

On an existing install, preview the commands first, then apply them as root:

```bash
levelrail-cli swap
sudo levelrail-cli swap --apply
```

The size defaults to the RAM size. Change it with `--size-mb N`, the `host.swap_size_mb` setting, or `LEVELRAIL_SWAP_MB` during install. `levelrail-cli doctor` shows a `host_swap` row.

Keep builds small. `build.max_parallel` sets how many builds run at once. At 0 (the default) it follows the CPU count: 1 on a 1 or 2 vCPU host, 2 on 4 vCPUs, more on bigger hosts. The BuildKit container also runs with a low CPU weight (`build.buildkitd_cpu_shares`, default 256 against the engine default of 1024), so a build slows down before the control plane does.

```bash
levelrail-cli settings runtime set build.max_parallel 1
levelrail-cli settings runtime set build.buildkitd_cpu_shares 256
```

Use the light profile: `--profile minimal` keeps single node, mesh, plugins and experimental features off. The installer suggests it when RAM is under 2 GB.

## Next steps

<CardGroup cols={2}>
  <Card title="Install on a server" href="/installing">
    Requirements and install.sh.
  </Card>
  <Card title="Install the CLI" href="/install-the-cli">
    levelrail-cli on your laptop or in CI.
  </Card>
  <Card title="Upgrade and uninstall" href="/upgrade-and-uninstall">
    Upgrade safely, roll back or remove.
  </Card>
</CardGroup>
