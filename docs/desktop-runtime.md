---
title: "Desktop runtime (managed VM)"
icon: "/assets/icons/download-simple.svg"
sidebarTitle: "Desktop runtime"
description: Run Levelrail in a private Linux VM on your Mac. Experimental, Apple silicon first. Apps run isolated from your files, with no host Docker install.
"og:url": "https://docs.levelrail.com/desktop-runtime"
---

The managed VM is a private, lightweight Linux virtual machine on your Mac that runs Levelrail, so the apps you deploy run isolated from your files. Widget-style apps such as OpenClaw are the intended use, and the VM has no access to your home directory by default.

This is experimental and not yet proven outside one test Mac. Every number and claim on this page is unverified beyond the test runs described below.

## Requirements

- macOS on Apple silicon (arm64). Intel Macs are not tested.
- Lima. A `limactl` on your `PATH` is used as is. Without one, `levelrail-cli vm lima install --yes` (the desktop app asks first) downloads the pinned Lima release into the Levelrail data folder and checks it against a checksum built into the CLI. An interrupted download resumes. `APP_LIMA_DOWNLOAD_BASE` points at a mirror (https only), and `APP_LIMA_DOWNLOAD_TIMEOUT` (30m) and `APP_LIMA_DOWNLOAD_STALL_TIMEOUT` (60s) bound the download.
- Hardware virtualization and a macOS version that supports the `vz` backend.
- An 8 GB laptop is the smallest budget we plan for. The default VM memory is 3 GiB (3072 MiB), which leaves macOS about 5 GB.

Docker does not need to be installed on the Mac. The Docker engine runs inside the VM.

## Turn it on

The `vm` commands stay closed until you set the experimental flag.

```bash
export APP_VM_EXPERIMENTAL=on
```

Without it, every `vm` command stops with a message that names the flag.

## First run

Create the VM from the pinned guest image. Init boots it, installs Docker inside it, runs the isolation self-check and copies the control plane in. The control plane must be a Linux build for arm64. Pass its path with `--control-plane-bin`.

```bash
export APP_VM_EXPERIMENTAL=on
levelrail-cli vm init --control-plane-bin /path/to/levelrail-linux-arm64
```

Init creates these files and folders, all under `~/Library/Application Support/Levelrail/vm/`:

- `settings.json`: the VM settings (memory, CPUs, disk, ports).
- `admin-credentials`: only for headless installs (see below), mode `0600`.
- `levelrail.yaml`: the VM template, mode `0600`.
- `lima/`: a private Lima home. The VM instance lives in `lima/levelrail`.

### Create your account

A new VM has no account and no password. When you run `vm init` or `vm start` in a terminal and nobody has registered yet, it prints a one time link:

```
http://levelrail.localhost:<port>/login#setup=<code>
```

Open it, choose a username and password, and you are signed in. Keep the link private: whoever uses it first becomes the admin. The code stops working once an account exists. The desktop app fills it in for you.

When output is captured by a script or CI, the code is not printed. Run `vm start` again in a terminal, or print the code yourself and paste it into the form at `/login`:

```bash
levelrail-cli vm shell
sudo env APP_DATA_DIR=/var/lib/levelrail/data /usr/local/bin/levelrail setup-token --plain
```

### Headless installs

Set `APP_ADMIN_PASSWORD` (and optionally `APP_ADMIN_USERNAME`, default `admin`) when you run `vm init`. The admin is created at first boot, and the credentials are kept in `admin-credentials` (mode `0600`, readable only by your user). The password is never printed. `--print-password` is deprecated: it now prints the registration link even when output is not a terminal.

VMs created by an earlier release already have an admin and keep working; their `admin-credentials` file still holds that password.

When the dashboard answers, `vm start` and `vm status` print its address:

```text
http://levelrail.localhost:<port>/
```

The port is chosen at init as described under [Ports](#ports). The host name is `levelrail.localhost` on purpose. Desktop mode serves only that host name, so the session cookie stays host-only and does not leak to other apps on other localhost ports. Browsers resolve `*.localhost` to your own machine, so no DNS is needed.

## Ports

```bash
levelrail-cli ports
levelrail-cli ports --runtime vm --json
levelrail-cli ports set --runtime vm --dashboard 8090
levelrail-cli ports set --runtime dev --http 8081 --https 8443 --yes
```

`ports` shows, for the dashboard, app HTTP and app HTTPS, the requested port, whether it is free, the program holding it when your account can see that, and a recommended port. Nothing else on the machine is stopped or changed. Ports below 1024 are probed, never assumed: if your account may not listen on one, it is reported as not allowed and a high port is recommended.

On a first start, `vm init` and `dev` show the same table. In a terminal you can press Enter to keep each recommendation or type another port. Scripts use the recommendation and print what was chosen and why. A port given as a flag must be usable, otherwise the command stops. On a first set up the desktop app takes the recommendation, and under **Advanced** you can choose ports before setup or change them later.

`ports set` checks that the new ports are free before saving anything. If the instance is running it asks for confirmation (`--yes` in scripts), because Levelrail and the apps in it restart briefly. If the dashboard does not come back healthy, the old ports are restored and it restarts again. If the restore fails too, the command says so and exits with an error. A running developer mode instance restarts itself in the terminal it was started from.

The managed VM forwards the dashboard and app HTTP only, on ports 1024 and above. Local instances listen on this computer only, so automatic HTTPS certificates do not apply, in particular when app ingress is moved off ports 80 and 443.

Developer mode saves its ports in `local-ports.json` in its data directory. These variables seed a first start: `APP_LOCAL_DASHBOARD_PORT` (8080), `APP_LOCAL_HTTP_PORT` (80), `APP_LOCAL_HTTPS_PORT` (443), `APP_LOCAL_AGENT_PORT` (9443), `APP_LOCAL_HTTP_FALLBACK_PORT` (8081), `APP_LOCAL_HTTPS_FALLBACK_PORT` (8443) and `APP_LOCAL_PORT_SCAN` (ports searched, 20). `APP_LOCAL_PORT_CHANGE_TIMEOUT` (5m) limits how long `ports set` waits for developer mode.

In the managed VM, apps listen on port 80 in the guest and your Mac reaches them on the ingress port, so the VM sets `APP_LOCAL_PUBLIC_HTTP_PORT` and app links carry that port. A VM created earlier picks this up with `vm upgrade --control-plane-bin PATH` using a build that includes the setting.

## Daily use

```bash
levelrail-cli vm start
levelrail-cli vm status
levelrail-cli vm status --json
levelrail-cli vm shell
levelrail-cli vm stop
```

Only one of `vm init`, `start`, `stop`, `upgrade`, `export`, `reset`, `uninstall` and `ports set` runs at a time, also across terminals and the desktop app. A second one is refused and changes nothing. `vm stop --force` is the exception: it stops the VM anyway and the running command fails. While one runs, `vm status --json` reports `operation`, `operation_since` and, during a boot, `starting_until`, and gives no dashboard address.

`vm shell` opens a shell inside the guest. The guest user has passwordless sudo, because the VM is the security boundary, not the user inside it.

## OpenClaw

The `openclaw` template (`ghcr.io/openclaw/openclaw:2026.10.5`) runs natively on arm64 in the VM. Give the VM at least 4096 MiB (`levelrail-cli vm set memory 4096`, 2 CPUs): the container uses about 0.9 to 1.27 GiB and the guest about 1.6 GiB of 3.9 GiB, so a 2048 MiB VM is too tight. The template's container limit stays at 2 GiB.

Apps are reached from your Mac through the ingress forward, at:

```text
http://<app>.levelrail.localhost:<ingress port>
```

Give the app that host name with this line in its compose file:

```yaml
x-levelrail-domains:
  openclaw-gateway: openclaw.levelrail.localhost
```

The install form does this when you set the domain. OpenClaw refuses proxied requests until `gateway.trustedProxies` lists the ingress network, so the template writes it on first start to `openclaw.json` from its `TRUSTED_PROXY_CIDR` setting (default `172.30.0.0/15`, the VM app network pool). Keep that setting equal to `APP_NETWORK_POOL`.

## Host Docker CLI access

Off by default. When on, the `docker` command on your Mac can use the engine inside the VM through a private unix socket in the VM's Lima folder.

<Warning>
Isolation is reduced while this is on. Containers started from your Mac skip Levelrail's deploy rules. A privileged one can read VM data (including the control plane database), remove the firewall that keeps the VM away from your Mac and your network, and fake the result of the checks below.
</Warning>

```bash
levelrail-cli vm set docker-socket on
levelrail-cli vm stop
levelrail-cli vm start
levelrail-cli vm docker-context --apply
docker --context levelrail ps
```

`vm docker-context` without `--apply` only prints the socket path and the command. Neither form changes your current docker context. The desktop app has the same switch.

While it is on, the isolation check is repeated every 300 seconds (`vm set isolation-recheck <60 to 3600>`). `vm start` starts a background `vm watch` process on your Mac before the VM boots, and `vm status` and `vm recheck` start one again if none is running. It runs a fresh copy of the check, and the desktop app does the same while it is open. If the Mac cannot list the VM several times in a row (`APP_VM_WATCH_LIST_ERRORS`, 3, stored at `vm init`), the watcher stops the VM. Interrupting `vm start` during the boot stops the VM. If a check fails, or cannot run, the VM is stopped from the Mac side. `vm recheck` runs one now, and `vm status` shows the last result. Something that breaks isolation and repairs it between two checks is not seen.

- Ports published by these containers are not forwarded to your Mac.
- Publishing on `0.0.0.0` (for example `-p 0.0.0.0:8080:80`) fails the check and stops the VM. A container with a restart policy that does this keeps the VM from starting.
- `-v` paths refer to folders inside the VM, not on your Mac.
- After using privileged containers you do not trust, `vm reset` is the only way back to a clean VM.

Turn it off with `levelrail-cli vm set docker-socket off`, restart the VM, and remove the context with `docker context rm levelrail`. This has not been tried on a real Mac yet.

## Shared folders

Nothing is shared until you add a folder. Every share is read-only, and writable shares do not exist.

```bash
levelrail-cli vm share add /Users/me/projects/site
levelrail-cli vm share add "/Users/me/Reference Docs" --guest-path /mnt/shares/reference
levelrail-cli vm share list
levelrail-cli vm share rm /mnt/shares/reference
levelrail-cli vm stop
levelrail-cli vm start
```

A share appears in the VM under `/mnt/shares/<name>`. Adding or removing one takes effect on the next start. Until then, `vm status` and `vm share list` mark it as waiting, or as removed but still mounted. `vm upgrade` is refused while a share change is waiting.

Everything inside a shared folder is readable in the VM, hidden files such as `.env` included. Share the smallest folder that does the job.

These are refused, both on `share add` and again on every start:

- the filesystem root, your home folder and any folder above it, and a whole volume under `/Volumes`
- system folders such as `/System`, `/Library`, `/etc` and `/usr`, and other users' home folders
- the Levelrail VM data folder, `~/Library`, `~/.ssh`, `~/.aws`, `~/.gnupg`, `~/.kube`, `~/.docker`, `~/.config` and every other hidden entry at the top of your home, plus folders named like those credential stores anywhere
- any path that goes through a symlink (give the real path), anything that is not an existing folder, and folders that a hidden symlink in your home points into

If a shared folder is moved, deleted, replaced by a symlink or replaced by a different folder, the VM does not start until you run `vm share rm` for it (and `vm share add` again if you want it back). Shares added by an earlier build need to be added again.

The folder is checked right before the VM configuration is written and again after boot. A program running as you that swaps the folder and swaps it back between those two checks is not detected.

Using a shared folder as an app bind mount is not verified yet.

## Resources and limits

Settings live in `settings.json`. Environment variables only seed that file at init. After init, change settings with `vm set`.

```bash
levelrail-cli vm set memory 3072
levelrail-cli vm set cpus 2
levelrail-cli vm set disk 40
levelrail-cli vm set dashboard-port 8090
levelrail-cli vm set ingress-port 8891
levelrail-cli vm set shares-max 8
levelrail-cli vm set docker-socket off
levelrail-cli vm set isolation-recheck 300
```

| Setting | Default | Limit | Env (seeds at init) |
| --- | --- | --- | --- |
| memory | 3072 MiB | at least 2048 MiB, at most 50% of host memory | `APP_VM_MEMORY_MIB`, `APP_VM_MEMORY_MIN_MIB`, `APP_VM_MEMORY_MAX_PERCENT` |
| cpus | 2 | 1 up to the host CPU count | `APP_VM_CPUS` |
| disk | 30 GiB | 10 to 1024 GiB, and it can only grow | `APP_VM_DISK_GIB` |
| dashboard-port | 8080, else the next free loopback port | 1024 or higher, not in use | `APP_VM_DASHBOARD_PORT` |
| ingress-port | 8880, else the next free loopback port | 1024 or higher, not in use | `APP_VM_INGRESS_PORT` |
| shares-max | 8 | 1 to 32 shared folders | `APP_VM_SHARES_MAX` |
| docker-socket | off | on or off, reduces isolation | `APP_VM_DOCKER_SOCKET` |
| isolation-recheck | 300 seconds | 60 to 3600, used while docker-socket is on | `APP_VM_ISOLATION_RECHECK_SEC` |

A change to memory, CPUs, ports or shared folders takes effect on the next start. `vm set` says so when the VM is running. The boot timeout defaults to 180 seconds and is set with `APP_VM_BOOT_TIMEOUT`.

Disk grows only. Shrinking is refused, and a disk increase is applied on the next start. The disk grow was tested once, from 10 GiB to 12 GiB.

### Measured on the test Mac

These numbers come from one Apple silicon Mac with a 2048 MiB, 2 CPU, 10 GiB VM. The 3 GiB default has not been measured.

- Fresh `vm init` took about 154 to 158 seconds with the guest image cached. The first run without a cached image took about 193 seconds.
- A stop and start of an existing VM took about 20 to 24 seconds.
- Idle with Docker running, the guest had 1950 MiB total and about 1525 MiB available. Used memory was about 424 MiB. The control plane used about 264 MB.
- Guest disk use after the first boot was about 3.1 GB.

Real use with apps such as OpenClaw, and use on an 8 GB machine, is not measured.

## What the isolation guarantees

On every start, the guest runs an eleven-check self-check, and `vm status` shows the result. The checks are `docker_socket`, `rules_loaded`, `publish_loopback`, `no_wildcard_publish`, `no_docker_tcp`, `app_pool_allowed`, `host_mounts`, `shares_readonly`, `host_unreachable`, `lan_unreachable` and `dns_allowed`. A failing check stops the VM.

- **No host files by default.** Nothing from your Mac is mounted unless you share a folder, and your home folder cannot be shared.
- **Shares are read-only.** `host_mounts` checks the number of mounts and `shares_readonly` checks that each is mounted read-only in the guest. Root inside the guest could try to remount one; whether the Mac side also refuses writes is not yet proven.
- **Only two ports leave the VM.** The dashboard and the app ingress are forwarded, both to loopback on your Mac (`127.0.0.1` and `[::1]`). Other guest ports are not forwarded automatically.
- **Links are withheld from a port squatter.** Browsers try `[::1]` first for `*.localhost`. While the VM runs, the CLI and desktop app print or open the dashboard or registration link only when the VM itself holds that address. If it is unheld or another program listens there, the link is withheld. A taken port is replaced at the next start. This is not yet proven on a real Mac.
- **No Docker socket on the host,** unless you turn on [host Docker CLI access](#host-docker-cli-access). The host needs no Docker installation.
- **No host clipboard or sound device.**
- **The guest cannot reach your Mac.** Guest and container traffic to the Mac's loopback is blocked, including through the gateway address and from containers that use host networking. The guest also cannot reach private and LAN addresses. Internet access works, and DNS works through the gateway.
- **App networks stay reachable.** The control plane unit sets `APP_NETWORK_POOL=172.30.0.0/15`, inside the Docker range the firewall allows. A pool in a dropped range (for example the default `10.88.0.0/14`) would make every app time out, so `app_pool_allowed` fails the check if `/etc/levelrail/controlplane.env` overrides it outside that range. `vm upgrade` rewrites the unit, so existing VMs pick the pool up.
- **Direct app access.** Apps are reached through ingress at `<app>.localhost`, with the normal ingress shield and authentication.

### What it does not guarantee

- **Passwordless sudo in the guest** is accepted, because the VM is the boundary. Anything running as the guest user can become root there.
- **Host-network containers are blocked at the firewall, but not rejected at deploy time.** Rejecting `network_mode: host` in the deployer is still a follow-up.
- **The guest sshd listens on all addresses,** on port 22. It is protected only by the guest input firewall.
- **Shared folders and host Docker access reduce isolation.** With either, the VM leaves Lima plain mode, and a catch-all rule keeps automatic port forwarding off.
- **Host Docker access removes most guarantees above** for anything that can reach the socket. See [host Docker CLI access](#host-docker-cli-access).
- **Lima overrides are refused.** Init and start refuse to run if the private Lima home has `default.yaml`, `override.yaml` or `always.yaml`, because Lima merges them into every instance.
- **Not a host for other people.** The desktop runtime is for running apps for yourself. It is not a way to host public apps.
- **Linux and Windows have no VM and make no isolation claim.**

## Troubleshooting

### Isolation status is stale or unreadable

`vm status` shows `Isolation: no result`, `unreadable` or `fail`. The status file is read only for the current boot, so an old file never counts. Restart the VM first.

```bash
levelrail-cli vm stop
levelrail-cli vm start
levelrail-cli vm status
```

If the status still says `fail`, read the `check <name>` lines it prints and do not use the VM until they pass. A failed check on start stops the VM for you.

### The home path is too long for Lima

`limactl create` can fail with a socket error. The instance keeps a Unix socket (`ssh.sock`) under `~/Library/Application Support/Levelrail/vm/lima/levelrail`, and the path must stay under 104 characters. A long macOS user name is enough to break it.

No setting moves the Lima home yet. In testing, the workaround was a short `HOME` for every `vm` command. This is unverified for everyday use.

```bash
HOME=/private/tmp/lv levelrail-cli vm init
HOME=/private/tmp/lv levelrail-cli vm status
```

### A port is taken

At start, a taken port is replaced by a free loopback port, and the CLI prints who holds it and the new numbers. The dashboard address changes with it. To pick a port yourself, use `ports set`, which restarts a running VM after you confirm.

```bash
levelrail-cli ports --runtime vm
levelrail-cli ports set --runtime vm --dashboard 8090
```

`vm set dashboard-port` also refuses a taken port, but only stores it for the next start. Neither was tried on a real VM yet.

### The disk fills up

`vm status` prints `Disk use`, which is the guest root filesystem. Grow the disk on a stopped VM, then start it.

```bash
levelrail-cli vm stop
levelrail-cli vm set disk 40
levelrail-cli vm start
```

### Other messages

- `not initialised; run lrail vm init first`: run `vm init` with the experimental flag set.
- `the VM already exists`: use `vm set` to change settings.
- `the VM is not running`: run `vm start` before `vm shell`.

## Not yet proven

- Intel Macs.
- Windows, and WSL2, which is design only.
- Linux desktops, which have no VM and no isolation claim.
- Shared folders on a real Mac: the mounts, read-only enforcement by the Mac side, switching an existing VM out of plain mode and back, and symlinks inside a shared folder.
- Upgrading an existing VM. The old guest unit stays until provisioning runs again, and only a fresh `vm init` was tested.
- Amd64 images, and Rosetta.
- Host Docker CLI access on a real Mac: the socket forward, the permissions on the socket, the periodic recheck, and stopping the VM when it fails.
- Rejecting `network_mode: host` at deploy time.
- Laptop sleep and wake, and guest clock sync.
- Real memory use with apps, at the 3 GiB default and on an 8 GB machine.
- Changing ports on a running VM, the restore after a failed change, naming the program that holds a port on a real Mac, and the desktop port screens.
- Repeated disk growth. Growing from 10 GiB to 12 GiB was tested once.

For the regular local setup without a VM, see [Run it on your laptop](/local-development).
