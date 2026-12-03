---
title: "Desktop app"
icon: "/assets/icons/download-simple.svg"
sidebarTitle: "Desktop app"
description: A small macOS and Windows app that watches your Levelrail servers from the tray and opens each dashboard in its own window. Built from the open repository, with unsigned CI builds.
"og:url": "https://docs.levelrail.com/desktop-app"
---

The desktop app is a thin native shell around your own Levelrail dashboard. The source lives in the `desktop/` folder of the repository and is one Tauri 2 codebase for macOS and Windows. This page describes what works today.

## Run it on this Mac

The macOS app ships its own `levelrail-cli` and drives a Levelrail on the same computer with it. `APP_DESKTOP_CLI` overrides it, and an installed copy is used when the app has none (Windows, source builds). Everything listens on loopback only.

The window opens on one card about this Mac. It says in plain words what state Levelrail is in and offers one main button: set up, start, create your account, open, or fix. Technical text sits behind **Details**, with a copy button. Developer mode, ports, Docker command access and the sign-in file are under **Advanced**. Remote servers are added under **Connect to a server somewhere else**.

- **Set up** uses the experimental [desktop runtime](desktop-runtime.md). It needs Apple silicon and Lima. A `limactl` you already have is used. Without one, the card names the download and its size, and pressing Set up fetches the pinned Lima release and checks it against a checksum built into the CLI. Set up then downloads the control plane that matches your CLI version, checks it against the release checksums and creates the VM. If a default port is taken on a first set up, the free one the CLI recommends is used.
- While a setup, start or other operation is in progress, here or in a terminal, the card shows it with no action buttons.
- **Fix it** appears when the dashboard address is held back or the VM has to restart. It stops and starts the VM.
- **Developer mode** (under Advanced) runs `levelrail-cli dev` against your existing Docker. It needs a control plane binary for your system, which releases do not ship for macOS yet.

When free disk is below `APP_DESKTOP_MIN_FREE_GIB`, Set up asks for a second click first. On a first run, Advanced also lists what was found on the computer.

### Registering on the private VM

When the running VM has no account yet, **Create your account** reads the one time setup code from inside the VM with `limactl shell levelrail sudo env APP_DATA_DIR=/var/lib/levelrail/data /usr/local/bin/levelrail setup-token --plain` and opens the dashboard at `/login#setup=<code>`, so the registration form is already filled in. You choose the username and password. The code is not logged or handed to the app's own page. Once an account exists, **Open Levelrail** shows the normal login page. A CLI whose `vm init` still creates an `admin` account keeps the older flow: the card says so and offers **Show sign-in details**. Developer mode and remote servers are unchanged.

### Moving or updating the app

While host Docker access is on, `vm start` leaves a `vm watch` process running from the app's bundle. It keeps running after you quit or move the app, and after an update it stays on the old version until the VM stops. Stop and start the VM after an update. Move the app out of the DMG to Applications before setting up, since a watcher started from the DMG keeps it from ejecting. Lima itself lives in the data folder, so moving the app does not affect it. A `levelrail-cli` you run in Terminal is separate from the bundled one and may be a different version.

## What it does

- Adds a server profile from a URL. The URL must use `https`. Plain `http` is accepted only for `localhost` and `127.0.0.1`. A URL with a username or password is rejected, and only the origin (scheme, host, port) is kept.
- Checks each profile against the server's public `/healthz` endpoint and shows the result as online, offline or unknown. An invalid certificate counts as offline and there is no way to bypass it.
- Shows a tray icon (menu bar on macOS) whose color and menu reflect the worst status across your profiles. The menu has Open dashboard, a Server picker that chooses which profile Open uses (the choice lasts for the session), Profiles, Refresh now and Quit.
- Opens the dashboard in an app window that loads the server's own origin. That window has no access to native commands: no capability is granted to remote pages, so scripts on the dashboard cannot call into the app.
- Keeps navigation inside the profile's origin. Links to other sites, and pop-up windows, open in your default browser instead.
- Sends a native notification when a profile changes between online and offline.
- Checks for app updates when an update feed is configured (see Auto update below). With no feed configured it never contacts anything.

Profiles are stored in a local file in the app data folder. It holds names and URLs only.

## Auto update

Updates use the Tauri updater and are off until you set both variables below. The feed must be served over `https`, and every update is verified against the public key before it installs. When a newer version is found the tray menu shows an Install update entry and a notification appears once per version. No key is shipped in the repository.

## Not included


- No sign in handling beyond the dashboard's own login page. The app stores no credentials, tokens or cookies of its own.
- No per-profile separation of cookies, no autostart.
- No signing or notarization. CI builds an unsigned DMG (macOS) and NSIS installer (Windows) as workflow artifacts. They are not published as a download, and the OS will warn on first launch.
- Not tested on Windows by hand. The Windows build is compiled and unit tested in CI only.

## Build from source

You need a Rust toolchain. The shared logic (URL rules, profile store, health client, status model) is a plain library crate and its tests run without a GUI:

```sh
cd desktop
cargo test -p levelrail-desktop-core
node --test ui-test/home.test.js
```

Building the app itself uses the Tauri 2 prerequisites for your platform:

```sh
cd desktop
cargo build -p levelrail-desktop
```

## Settings

| Variable | Default | Meaning |
| --- | --- | --- |
| `APP_DESKTOP_HTTP_TIMEOUT_SECONDS` | `10` | Timeout for the health check request. Invalid or zero values use the default. |
| `APP_DESKTOP_POLL_SECONDS` | `30` | Seconds between status checks of your servers. |
| `APP_DESKTOP_CLI` | unset | Path to a `levelrail-cli` to use instead of the bundled or installed one. |
| `APP_DESKTOP_CLI_TIMEOUT_SECONDS` | `300` | Upper bound for starting or stopping a local runtime. |
| `APP_DESKTOP_SETUP_TIMEOUT_SECONDS` | `3600` | Upper bound for downloading, creating and starting the VM. Keep it above `APP_VM_FIRST_BOOT_MAX`. |
| `APP_DESKTOP_STOP_GRACE_SECONDS` | `150` | How long a command that timed out may clean up before it is killed. |
| `APP_DESKTOP_DETECT_TIMEOUT_SECONDS` | `5` | Upper bound for each first run check (Docker, disk, developer instance). |
| `APP_DESKTOP_MIN_FREE_GIB` | `10` | Free disk below this warns before VM setup. Invalid or zero values use the default. |
| `APP_VM_SOCKET_PATH_MAX` | `104` | Socket path limit used to find the VM's Lima folder, the same setting the CLI reads. |
| `APP_DESKTOP_UPDATE_ENDPOINT` | unset | HTTPS URL of the update feed. Updates stay off while this or the key is unset. |
| `APP_DESKTOP_UPDATE_PUBKEY` | unset | Public key that update signatures are checked against. |
| `APP_DESKTOP_UPDATE_CHECK_HOURS` | `24` | Hours between update checks. Invalid or zero values use the default. |

The custom link scheme for the app is `levelrail-app://`. It is reserved for a later slice and is not registered yet.
