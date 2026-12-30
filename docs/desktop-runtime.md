---
title: "Desktop runtime (managed VM)"
icon: "/assets/icons/download-simple.svg"
sidebarTitle: "Desktop runtime"
description: Run Levelrail in a private Linux VM on your Mac. Beta, Apple silicon. Apps run isolated from your files, with no host Docker install.
"og:url": "https://docs.levelrail.com/desktop-runtime"
---

The managed VM is a private, lightweight Linux virtual machine on your Mac that runs Levelrail, so the apps you deploy run isolated from your files. Widget-style apps such as OpenClaw are the intended use, and the VM has no access to your home directory by default.

This is a beta and not yet proven outside one test Mac. Every number and claim on this page is unverified beyond the test runs described below.

## Requirements

- macOS 13 or newer on Apple silicon (arm64), 8 GiB of memory and 10 GiB of free disk. `vm init` checks these first. Intel Macs are not tested and need `APP_VM_ALLOW_INTEL=on`.
- Lima. A `limactl` on your `PATH` is used as is. Without one, `levelrail-cli vm lima install --yes` (the desktop app asks first) downloads the pinned Lima release into the Levelrail data folder and checks it against a checksum built into the CLI. An interrupted download resumes. `APP_LIMA_DOWNLOAD_BASE` points at a mirror (https only), and `APP_LIMA_DOWNLOAD_TIMEOUT` (30m) and `APP_LIMA_DOWNLOAD_STALL_TIMEOUT` (60s) bound the download.
- Hardware virtualization and a macOS version that supports the `vz` backend.
- An 8 GB laptop is the smallest budget we plan for. The default VM memory is 3 GiB (3072 MiB), which leaves macOS about 5 GB.

Docker does not need to be installed on the Mac. The Docker engine runs inside the VM.

Setup downloads a guest image of about 900 MB and the VM uses about 6 GB of disk afterwards. The download stays on the Mac until you remove it with `vm clean --yes`.

## Availability

The `vm` commands are on by default on macOS. To turn them off, set `APP_VM_ENABLED=off`.

If this Mac cannot run the VM, use a remote server: install it on a Linux machine, then run `levelrail-cli login https://<your-server>`.

## First run

Create the VM and start it:

```bash
levelrail-cli vm init
levelrail-cli vm open
levelrail-cli vm login
levelrail-cli deploy --profile this-mac
```

Init checks this Mac, creates the VM from the pinned guest image, installs Docker inside it, runs the isolation self-check and installs the signed server release that matches your CLI. Without a `limactl` it asks to download the pinned Lima (`--yes` does not ask). `vm open` opens the dashboard and `vm login` saves a token as the profile `this-mac`.

To install your own Linux arm64 build of the server instead, pass `--control-plane-bin /path/to/levelrail-linux-arm64`.

Init creates these files and folders, all under `~/Library/Application Support/Levelrail/vm/`:

- `settings.json`: the VM settings (memory, CPUs, disk, ports).
- `admin-credentials`: only for headless installs (see below), mode `0600`.
- `levelrail.yaml`: the VM template, mode `0600`.
- `proxy-url` and `company-ca.pem`: only when you set a proxy or a company CA, mode `0600`.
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

The port is chosen at init as described under [Ports](#ports). The host name is `levelrail.localhost` on purpose. Desktop mode serves only that host name, so the session cookie stays host-only and does not leak to other apps on other localhost ports. Most current browsers resolve `*.localhost` to your own machine by themselves. Safari, scripts and older macOS versions ask the system, which may not answer; `doctor --local` checks this and shows the choices.

## Daily use

```bash
levelrail-cli vm start
levelrail-cli vm status
levelrail-cli vm open
levelrail-cli vm status --json
levelrail-cli vm shell
levelrail-cli vm stop
```

Only one of `vm init`, `start`, `stop`, `upgrade`, `export`, `reset`, `uninstall` and `ports set` runs at a time, also across terminals and the desktop app. A second one is refused and changes nothing. `vm stop --force` is the exception: it stops the VM anyway and the running command fails. While one runs, `vm status --json` reports `operation`, `operation_since` and, during a boot, `starting_until`, and gives no dashboard address.

`vm shell` opens a shell inside the guest. The guest user has passwordless sudo, because the VM is the security boundary, not the user inside it. `vm shell -- CMD ARGS` runs one command and exits with its code.

`vm --help` lists the commands by task, `vm <command> --help` shows one with its flags, and `vm help all` prints every limit and setting. `vm start` warns when this Mac has little free disk and refuses when it is nearly full (`--allow-low-disk`, limits `APP_VM_START_WARN_FREE_GIB` and `APP_VM_START_MIN_FREE_GIB`).

### Start at login

`levelrail-cli vm autostart on` starts the VM when you log in, `off` removes that and `status` shows it.

### Restart

`levelrail-cli vm restart` stops and starts the VM and applies saved settings.

### Reclaim disk space

`levelrail-cli vm reclaim` gives the Mac back the space the VM no longer uses. `vm clean` lists unused downloads, and `vm clean --yes` removes them.

### After an upgrade that did not finish

`levelrail-cli vm recover` shows what happened. `--restore --yes` puts the backup back and `--keep` keeps what runs now.

### Remove the VM

`levelrail-cli vm uninstall --yes` deletes the VM and all its data (`vm destroy --yes` is the same). `vm reset --yes` does that and keeps credentials on request.

### Sign in from this Mac

`levelrail-cli vm login` saves a short lived token as the profile `this-mac`.

### A lost or damaged settings file

If `settings.json` is gone or damaged while the VM still exists, stop the VM (`vm stop`) and run `vm init`. It offers to rebuild the file from the VM's own config: memory, CPUs, disk and ports. Host Docker access, private hosts, the proxy, the company CA and shared folders come back off. A damaged file is kept under another name and nothing is deleted. A config that Levelrail did not write is refused. Until one start has completed, `vm recreate` and `vm upgrade` are refused and the server is not replaced; that start keeps every upgrade backup it finds.

## Looking inside the VM

`vm top` shows what uses the processor and memory, `vm speed` times the same small jobs on the Mac and in the VM, `vm os-updates status` lists waiting security updates, and `vm clean` lists unused downloads (`--yes` removes them), including the guest image this install downloaded once setup has finished. It also shows old data kept inside the VM, which `--yes` never removes. `vm reset-password [--user NAME]` sets a temporary password for a forgotten one and shows it once, on a terminal only. `vm status` may suggest another memory size from recent readings; it never changes it. `vm init`, `vm start` and `vm recreate` take `--json` for scripts: one object per line, then a result with a fixed code.

## Backup, network and recovery

- `vm export <file>` copies the server's database and settings. App volumes and databases are included only with `--with-data`, which stops apps briefly, asks first (`--yes` skips the question) and starts them again. Free space margin: `APP_VM_BACKUP_SPACE_MARGIN_PERCENT` (10). Restart limit: `APP_VM_BACKUP_RESTART_TIMEOUT` (5m).
- `vm set time-machine exclude` keeps the VM disk out of Time Machine, `include` puts it back and `status` shows which applies.
- `vm egress test <host:port>` says whether a listed private host answers from this Mac and from the VM (`APP_VM_EGRESS_TEST_TIMEOUT`, 5s).
- `vm start` and `vm status` warn when a route on this Mac, often from a VPN or home network, overlaps the addresses the VM uses.
- After a crash or power cut, `vm start` clears a VM reported as broken with one forced stop. It changes nothing while a process of the VM may still be running and never deletes the VM.
- `doctor --always-on` shows what would stop this Mac coming back after a power cut.
- `uninstall --plan` lists every part on this Mac; `uninstall` asks about each.

## Restore an export

`levelrail-cli vm import archive.tar` puts a `vm export` archive back into an existing, running VM. It restores the server's data and, for `--with-data` archives, app volumes and databases. Host settings in the archive (ports, shared folders, private hosts) are not applied.

It checks the whole archive first, shows what will be replaced and asks. Without a terminal pass `--yes --sha256 SUM` with the checksum that export printed. An encrypted archive needs `--identity KEYFILE`. The checksum only proves the file is the one you meant, so import only archives you made.

Apps and databases stop while it runs. If anything fails, the restored server does not answer, or the network isolation check does not pass, the previous data is put back (a failed isolation check also stops the VM).

If the Mac loses power or the command is killed during the swap, the server stays stopped. Run `levelrail-cli vm recover`, then `vm recover --restore --yes` to put the old data back, or `vm recover --keep` if the swap had finished.

The archive's desktop token is not restored, but API tokens and sessions from the time of the export work again. After a successful import the previous data stays in `/var/lib/levelrail/replaced-<time>` in the VM until you delete it.

The size limits are `APP_VM_RESTORE_MAX_GIB` (200) and `APP_VM_RESTORE_MAX_ENTRIES`. `APP_VM_RESTORE_RESERVE_GIB` (5) is Mac disk space an import never uses (it needs about twice the unpacked data free on top of that), and sparse files are refused. Volumes are restored without their labels when the VM did not have them, and file capabilities inside volumes are not kept.

An archive with anything `vm export` would not write is refused, including a link in the server data that points outside it.

## Before a deploy

`deploy` warns about names that differ only by case (fine on a Mac, broken on Linux), downloads files that are only in iCloud before packing them, and `deploy --build-local` says when the server's processor differs from this one. `doctor --security-tools` lists the security tools and network filters macOS has loaded. A server with only ssh open: `connect --ssh user@host`.

## Shared setup file

One person can export proxy, company certificate, allowed private hosts and sizes with `levelrail-cli vm config export team.json`. A colleague applies it with `levelrail-cli vm config apply team.json`, which shows every change and asks first. Without a terminal, pass `--yes --sha256 SUM`. The file never holds a password, token or shared folder. The download mirror is only printed as an environment line.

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

## Work network: private hosts, proxy and company CA

By default the VM reaches the internet but no private address. On a company network you can open single hosts, set a proxy and add your company's root certificates. All of it is off until you set it.

```bash
levelrail-cli vm egress add git.corp.example:443
levelrail-cli vm egress add 10.20.0.15:5432
levelrail-cli vm egress list
levelrail-cli vm egress rm git.corp.example:443

levelrail-cli vm set proxy http://proxy.corp.example:3128
levelrail-cli vm set no-proxy .corp.example,10.0.0.0/8
levelrail-cli vm set ca-file ~/Downloads/company-root.pem
```

**Private hosts.** One entry opens one exact host on one TCP port, for the VM and every app in it. Wildcards and address ranges are refused, and so are loopback, link local and cloud metadata addresses, the VM's own networks and every address of your Mac. Only IPv4 is supported. A change applies to a running VM at once, and removing a host also cuts its open connections. `vm status` and `vm egress list` show a removed host as `closing` while the VM may still reach it, and `unknown` when a start did not finish. Restart the VM in that case.

**Names are pinned.** Your Mac looks a name up when you add it, and only those addresses are opened. If DNS later gives another answer, nothing new opens. `vm start` prints a warning, and `vm egress refresh` looks all names up again, shows what changed and takes it over. An address can belong to another device on another network, so remove hosts you no longer need. If an open address becomes one of your Mac's own, for example after joining another Wi-Fi, a background `vm watch` process closes it at its next check, every 300 seconds by default (`vm set isolation-recheck`). It stays closed until `vm egress refresh` or the next start. If it cannot be closed, the VM is stopped.

**Proxy.** It is used by the package installer, the Docker engine and the control plane in the VM, from the first boot on. A proxy on a private address is opened for you. A proxy on your Mac's own loopback cannot be used. If the proxy needs a password, run `vm set proxy -` and enter the URL there, so it does not land in your shell history. The password is kept in private files on your Mac and in the VM, and is never shown by `vm status` or included in `vm export`. Running apps do not get the proxy setting or the password. Image builds get a proxy only when it has no password, see below. The Docker engine and the control plane do use the password on behalf of whoever can deploy: an image reference such as `registry.corp.example/app`, or a Git address, is fetched through the proxy with it. So anyone who can deploy in this VM can make it contact whatever the proxy allows your account to reach. Apps can still connect to the proxy's address, and through it reach whatever the proxy allows without a password. Named private hosts are contacted directly.

**Company CA.** The file must hold only CA certificates in PEM format. A copy is stored, so a later change to your file has no effect until you set it again. The VM and its Docker engine then trust these certificates for every connection. App containers and builds do not get them yet.

**Image builds.** A proxy without a password is given to build steps, so `RUN npm install` or `pip install` can download through it. For Dockerfiles it is passed as the standard `HTTP_PROXY` build arguments, which are left out of the image history and the cache key. If a Dockerfile declares `ARG HTTP_PROXY`, or copies it into `ENV` or a file, the proxy address ends up in that image. A build argument you set yourself wins.

A proxy with a password is never given to build steps: any step could print it or save it in the image. The build log says so, and steps that download fail behind such a proxy. Point the VM at a proxy without a password, such as a local authenticating relay on your network, if you need builds to download.

The company CA works differently for the two builders. Automatic (Railpack) builds mount it into every step and do not save it in the image. There is no clean way to do that for a Dockerfile, so it is offered as a build secret that each downloading step has to ask for:

```dockerfile
RUN --mount=type=secret,id=levelrail-ca,target=/run/secrets/levelrail-ca.pem \
    SSL_CERT_FILE=/run/secrets/levelrail-ca.pem NODE_EXTRA_CA_CERTS=/run/secrets/levelrail-ca.pem \
    npm ci
```

`pip` reads `SSL_CERT_FILE` in recent versions, older ones need `PIP_CERT`. The secret is never part of a layer. The app itself does not trust the CA at run time.

The proxy, `no-proxy` and the CA apply on the next start. Use `off` to remove one. Your Mac's own `HTTP_PROXY`, `HTTPS_PROXY` and `NO_PROXY` are never copied into the VM.

To set these before the first boot, run `vm init --no-start`, set them, then `vm start`. For scripts, `APP_VM_PRIVATE_HOSTS` (comma separated), `APP_VM_PRIVATE_HOSTS_MAX`, `APP_VM_PROXY`, `APP_VM_NO_PROXY` and `APP_VM_CA_FILE` seed the first `vm init` and are ignored afterwards.

These settings live on your Mac, and neither the dashboard nor the API in the VM can change them. The list is enforced by the firewall inside the VM, so the `private_hosts` check fails when an address is open that you did not name. A program that gains root in the VM could still change that firewall, and fake the check.

## Ubuntu package mirror

On a network that allows only a company mirror, set `APP_VM_PACKAGE_MIRROR` to an https address before `vm init`. It replaces the guest's Ubuntu package source, and package signatures are still checked. Security updates still come from Ubuntu. Change or remove it later with `vm set package-mirror <url|off>`. Point it at the `ubuntu-ports` tree on Apple silicon and at the `ubuntu` tree on Intel. A private mirror address must also be allowed with `vm egress add <host:443>`. The VM image itself still comes from `cloud-images.ubuntu.com`, or `APP_DOWNLOAD_MIRROR`.

## Blocked downloads

`APP_DOWNLOAD_MIRROR` (https) is tried before the official address for Lima and the server binary, as `<mirror>/<original host and path>`. `APP_LIMA_DOWNLOAD_FILE` installs a Lima archive you already have and `APP_VM_IMAGE_FILE` uses a guest image file you already have. Checksums and signatures still apply.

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
| private-hosts-max | 16 | 1 to 64 private hosts | `APP_VM_PRIVATE_HOSTS_MAX` |
| isolation-recheck | 300 seconds | 60 to 3600, used while docker-socket is on or a private host is open | `APP_VM_ISOLATION_RECHECK_SEC` |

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

On every start, the guest runs a twelve-check self-check, and `vm status` shows the result. The checks are `docker_socket`, `rules_loaded`, `private_hosts`, `publish_loopback`, `no_wildcard_publish`, `no_docker_tcp`, `app_pool_allowed`, `host_mounts`, `shares_readonly`, `host_unreachable`, `lan_unreachable` and `dns_allowed`. A failing check stops the VM.

- **No host files by default.** Nothing from your Mac is mounted unless you share a folder, and your home folder cannot be shared.
- **Shares are read-only.** `host_mounts` checks the number of mounts and `shares_readonly` checks that each is mounted read-only in the guest. Root inside the guest could try to remount one; whether the Mac side also refuses writes is not yet proven.
- **Only two ports leave the VM.** The dashboard and the app ingress are forwarded, both to loopback on your Mac (`127.0.0.1` and `[::1]`). Other guest ports are not forwarded automatically.
- **Links are withheld from a port squatter.** Browsers try `[::1]` first for `*.localhost`. While the VM runs, the CLI and desktop app print or open the dashboard or registration link only when the VM itself holds that address. If it is unheld or another program listens there, the link is withheld. A taken port is replaced at the next start. This is not yet proven on a real Mac.
- **No Docker socket on the host,** unless you turn on [host Docker CLI access](#host-docker-cli-access). The host needs no Docker installation.
- **No host clipboard or sound device.**
- **The guest cannot reach your Mac.** Guest and container traffic to the Mac's loopback is blocked, including through the gateway address and from containers that use host networking. The guest also cannot reach private and LAN addresses, except the exact hosts you [name yourself](#work-network-private-hosts-proxy-and-company-ca). Internet access works, and DNS works through the gateway.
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

- `not initialised; run lrail vm init first`: run `vm init`.
- `the VM already exists`: use `vm set` to change settings.
- `the VM is not running`: run `vm start` before `vm shell`.

## When something does not work

- `vm logs` also takes `--follow`, `--since 10m`, `--errors` and `--unit engine`. While the VM is stopped it prints the copy saved at the last stop.
- `dev` stops if your data is in another container engine, waits while the engine restarts, and warns when the engine is small. `dev --fresh-engine` starts empty.
- Run `vm` and `dev` without `sudo`.
- `deploy` warns about lock files that list only macOS builds, and about variables that point at `localhost`.
- "No route to host" for a server on your network can mean your terminal app lacks the Local Network permission.

The sign-in saved by `connect --ssh` is sent only while your own ssh holds the local port (checked with `lsof`; without it the sign-in is not sent).

## Not yet proven

- Intel Macs.
- Windows, and WSL2, which is design only.
- Linux desktops, which have no VM and no isolation claim.
- Builds behind the proxy and with the company CA on a real VM.
- Private hosts, the proxy and the company CA on a real VM. The firewall rules were tested in a Linux container only.
- Shared folders on a real Mac: the mounts, read-only enforcement by the Mac side, switching an existing VM out of plain mode and back, and symlinks inside a shared folder.
- Upgrading an existing VM. The old guest unit stays until provisioning runs again, and no upgrade has run on a real VM.
- `vm restart` on a real VM.
- Apps that are running while an automatic security update installs, and a reboot after one.
- Amd64 images, and Rosetta.
- Host Docker CLI access on a real Mac: the socket forward, the permissions on the socket, the periodic recheck, and stopping the VM when it fails.
- Rejecting `network_mode: host` at deploy time.
- Laptop sleep and wake, and guest clock sync.
- Real memory use with apps, at the 3 GiB default and on an 8 GB machine.
- Changing ports on a running VM, the restore after a failed change, naming the program that holds a port on a real Mac, and the desktop port screens.
- Repeated disk growth. Growing from 10 GiB to 12 GiB was tested once.

For the regular local setup without a VM, see [Run it on your laptop](/local-development).
