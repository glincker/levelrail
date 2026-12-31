---
title: "macOS runtime"
tag: "Beta"
sidebarTitle: "macOS runtime"
description: "Check a Mac, run Levelrail in a managed Lima VM, keep it running with launchd, and know what is and is not supported."
"og:url": "https://docs.levelrail.com/macos-runtime"
---

A Mac runs Levelrail through a private Linux VM managed by Lima. This page covers readiness checks, VM controls and launchd. For joining a Mac as a node agent see [macOS node agent](/macos-agent).

<Warning>
Beta. The `vm` commands are on by default on macOS; `APP_VM_ENABLED=off` turns them off. The checks and launchd commands below were unit tested with fakes. They have not been run against a real VM from a published release.
</Warning>

## Quick start

```bash
lrail doctor macos
lrail vm init
lrail vm status
```

`vm init` installs the signed server release. Without a `limactl` it asks to download the pinned Lima and checks it (`lrail vm lima install --yes` does only that step). A `limactl` you installed yourself, for example with `brew install lima`, is used as is.

`doctor macos` works offline and exits 1 when a check fails. It reports:

| Check | Fails when |
| --- | --- |
| CPU architecture | not Apple silicon (an Intel Mac only warns with `APP_VM_ALLOW_INTEL=on`) |
| macOS version | older than `APP_MACOS_MIN_VERSION` (default 13) |
| Lima | `limactl` is not on PATH |
| Virtualization support | the kernel reports no hypervisor |
| Disk space for the VM | warns under `APP_VM_PREFLIGHT_MIN_FREE_GIB` (default 40 here, 10 for setup) |
| Loopback ports | warns when the VM dashboard or ingress port is taken |

## Checks before setup

`vm init` and `vm recreate` refuse a Mac that cannot run the VM, before anything is created or deleted:

| Needs | Setting |
| --- | --- |
| Apple silicon | `APP_VM_ALLOW_INTEL=on` tries an Intel Mac (untested) |
| macOS 13 or newer | `APP_MACOS_MIN_VERSION` |
| Hypervisor support (`kern.hv_support`) | none |
| 10 GiB of free disk | `APP_VM_PREFLIGHT_MIN_FREE_GIB` |
| 8 GiB of memory | `APP_VM_PREFLIGHT_MIN_MEMORY_GIB` |

A blocked Mac can use a remote server: install it on a Linux machine, then run `levelrail-cli login https://<your-server>`. A blocked virtualization framework, blocked download or proxy and certificate error from Lima is reported the same way.

## VM controls

CPU, memory and disk are settings stored in a host file. The environment only seeds them at `vm init`.

```bash
lrail vm set memory 4096
lrail vm set cpus 4
lrail vm set disk 60
lrail vm status      # shows values waiting for a restart
lrail vm logs        # control plane journal from the guest
```

Memory is capped to a share of host memory (`APP_VM_MEMORY_MAX_PERCENT`, default 50). A changed value applies at the next `vm stop` and `vm start`.

## First boot and unfinished setup

The first boot installs packages, so it has its own limit: `APP_VM_FIRST_BOOT_TIMEOUT` (default 20m), extended while the guest keeps making progress up to `APP_VM_FIRST_BOOT_MAX` (45m). Progress must be no older than `APP_VM_FIRST_BOOT_STALL` (5m). Later starts use `APP_VM_BOOT_TIMEOUT` (180s). A VM that has not passed the isolation check when its window ends is stopped.

If setup is cut off, `levelrail-cli vm start` finishes it, including the control plane saved at `vm init`. After `APP_VM_SETUP_ATTEMPTS` (3) failed boots the VM should be created again:

```bash
levelrail-cli vm recreate    # asks first, and refuses a VM that finished setup
```

## Keep it running with launchd

```bash
lrail launchd print agent --binary /usr/local/bin/levelrail-agent
lrail launchd install agent --binary /usr/local/bin/levelrail-agent \
  --env APP_CONTROL_PLANE_ADDR=<host:port>
lrail launchd status
lrail launchd uninstall agent
```

Units are per-user, in `~/Library/LaunchAgents`, labelled `com.levelrail.agent` or `com.levelrail.control-plane`. Logs go to `~/Library/Logs/Levelrail`. The respawn gap is `APP_LAUNCHD_THROTTLE_SECONDS` (default 30). Enrol the agent once in the foreground first. Tokens and secrets are refused in `--env`; keep them in the service env file.

## Intel Macs

The CLI works. The desktop app needs Apple silicon, and the VM is not supported. Use `levelrail-cli dev` with a container engine that is already installed, or a remote Linux server.

## Install

`install-cli.sh` picks the darwin binary for arm64 or amd64 and verifies it against `checksums.txt`, and against the release signature when `cosign` is present.

## Supported and not supported

- Supported: Apple silicon (Intel only with `APP_VM_ALLOW_INTEL=on`, untested), macOS 13 or newer, Lima with the vz driver, a node agent under launchd.
- Not supported: running the control plane natively on macOS, Docker Desktop managed by Levelrail, host folder mounts into the VM, Windows or Linux hosts for these commands.
- Binaries are not notarized by Apple.
