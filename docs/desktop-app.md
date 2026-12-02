---
title: "Desktop app"
icon: "/assets/icons/download-simple.svg"
sidebarTitle: "Desktop app"
description: A small macOS and Windows app that watches your Levelrail servers from the tray and opens each dashboard in its own window. Early source only, built from the open repository.
"og:url": "https://docs.levelrail.com/desktop-app"
---

The desktop app is a thin native shell around your own Levelrail dashboard. The source lives in the `desktop/` folder of the repository and is one Tauri 2 codebase for macOS and Windows. This page describes what the first slice does and what it does not do yet.

## What it does

- Adds a server profile from a URL. The URL must use `https`. Plain `http` is accepted only for `localhost` and `127.0.0.1`. A URL with a username or password is rejected, and only the origin (scheme, host, port) is kept.
- Checks each profile against the server's public `/healthz` endpoint and shows the result as online, offline or unknown. An invalid certificate counts as offline and there is no way to bypass it.
- Shows a tray icon (menu bar on macOS) whose color and menu reflect the worst status across your profiles, with one entry per profile that opens its dashboard.
- Opens the dashboard in an app window that loads the server's own origin. That window has no access to native commands: no capability is granted to remote pages, so scripts on the dashboard cannot call into the app.
- Keeps navigation inside the profile's origin. Links to other sites, and pop-up windows, open in your default browser instead.
- Sends a native notification when a profile changes between online and offline. This is a stub for later work.

Profiles are stored in a local file in the app data folder. It holds names and URLs only.

## What it does not do yet

- No sign in handling beyond the dashboard's own login page. The app stores no credentials, tokens or cookies of its own.
- No background polling. Status is checked at startup, when you add a profile, and when you press refresh.
- No per-profile separation of cookies, no local VM control, no auto update and no autostart.
- No installers, signing or notarization. The app is built from source only, and there is no download.
- Not tested on Windows by hand. The Windows build is compiled and unit tested in CI only.

## Build from source

You need a Rust toolchain. The shared logic (URL rules, profile store, health client, status model) is a plain library crate and its tests run without a GUI:

```sh
cd desktop
cargo test -p levelrail-desktop-core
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

The custom link scheme for the app is `levelrail-app://`. It is reserved for a later slice and is not registered yet.
