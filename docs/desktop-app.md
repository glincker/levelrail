---
title: "Desktop app"
icon: "/assets/icons/download-simple.svg"
sidebarTitle: "Desktop app"
description: A macOS app for Apple silicon that runs Levelrail on your Mac, watches your other Levelrail servers from the menu bar and opens their dashboards.
"og:url": "https://docs.levelrail.com/desktop-app"
---

The desktop app runs Levelrail on your Mac and keeps an eye on your other Levelrail servers from the menu bar.

## Download

Get the latest version from the [download page](https://levelrail.com/download/) (latest version: ![Mac app version](https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Flevelrail.com%2Fdownload%2Fdata.json&query=%24.release.version&label=Mac%20app)). It needs a Mac with Apple silicon and macOS 13 or later. There is no published Windows or Intel Mac build yet. See [Windows](#windows).

The app is signed with an Apple Developer ID and notarized by Apple. Open the disk image and drag Levelrail into Applications. To check the download, compare it with the SHA-256 file on the same release page.

## Windows

A Windows app is coming with a later desktop release. There is nothing to download yet. When it is published, the installer and its SHA-256 file will be on that desktop release page, and this page will link to it.

The first Windows release is planned as a way to manage your Levelrail servers. Running Levelrail on the PC itself is planned as a preview and needs a container engine on the PC.

Until then, on Windows you can use the dashboard in a browser or [install the command line tool](/install-the-cli).

## This Mac

The app can set up and run Levelrail in a private Linux VM on your Mac, called This Mac. See [Desktop runtime](/desktop-runtime) for what the VM does. It is a beta.

- Start and stop it from the app or the menu bar.
- Deploy a folder or a starter app.
- See apps, logs, variables, deployments and databases.
- Opening the dashboard signs you in with a single use link, made from a password saved in your Keychain. Accounts with two-factor sign in as usual. You can require the password instead, in Settings.

## Your other servers

- Add a server by URL. It must use `https`. Plain `http` is accepted only for `localhost`, `127.0.0.1` and `levelrail.localhost`. A URL with a username or password is rejected.
- The app checks each server's public `/healthz` endpoint every 30 seconds and shows it as online, offline or unknown. An invalid certificate counts as offline, with no way to bypass it.
- The menu bar icon shows the worst status across your servers, and you get a notification when a server goes online or offline.
- A server's dashboard opens in your default browser.
- To see a server's apps and databases in the app, pair with it. Approve the sign-in in your browser, or enter a pairing code from the dashboard's **Connect CLI** button. The bundled command line tool keeps the token. The app renews it before it gets old, if the token is allowed to.
- Disconnecting deletes the saved token from your Mac. The server accepts it until it expires or you revoke it there.

To connect from a terminal or another client instead, see [Connect another computer](how-to/connect-another-computer.md).

## Settings in the app

You can have Levelrail open when you log in (it starts in the menu bar), and also start This Mac then. Both are off until you turn them on. The app can also tell you when a folder or starter run finishes, and can make a diagnostics file for a bug report. It does not send that file anywhere.

## Servers in the menu bar

This is not in a published download yet. It is planned for version 0.2.0.

The menu bar lists the servers behind each Levelrail you have connected to the app, and behind This Mac while it is running. Each one shows its health: Online, Cordoned, Offline, Pending or Unknown.

- Click a server to open its page in the dashboard.
- A long list is cut at 15 servers. The last entry opens the full list.
- The lists refresh every two minutes, and when you press Refresh now.
- Listing servers needs a sign-in with full access. With less access, an older server, an offline server or no answer, no list is shown.

## Updates

The downloaded app has no update feed set, so get new versions from the download page. The app checks for its own updates only when both the feed URL and the public key below are set. The feed must use `https`, and each update is checked against the key before it installs.

## Environment variables

The app reads these from its own environment.

| Variable | Default | Meaning |
| --- | --- | --- |
| `APP_DESKTOP_HTTP_TIMEOUT_SECONDS` | `10` | Timeout for the health check request. |
| `APP_DESKTOP_POLL_SECONDS` | `30` | Seconds between server status checks. |
| `APP_DESKTOP_UPDATE_ENDPOINT` | unset | HTTPS URL of the update feed. |
| `APP_DESKTOP_UPDATE_PUBKEY` | unset | Public key that update signatures are checked against. |
| `APP_DESKTOP_UPDATE_CHECK_HOURS` | `24` | Hours between update checks. |

A number that is invalid or zero uses the default.
