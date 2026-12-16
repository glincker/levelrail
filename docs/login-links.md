---
title: "One-time login links"
description: Print one URL that signs a person into the dashboard once, with no password or passkey, for remote and development servers.
"og:url": "https://docs.levelrail.com/login-links"
---

A login link signs one person into the dashboard without a password or passkey. It is meant for reaching a remote or development server from a new browser.

## Make a link

```bash
levelrail-cli auth login-link                              # for your own account
levelrail-cli auth login-link create --user dev@example.com  # same, with the verb spelled out
levelrail-cli auth login-link --user dev@example.com --ttl 2m
levelrail-cli auth login-link list                         # outstanding links
levelrail-cli auth login-link revoke <id>                  # cancel one
```

The URL is printed alone on stdout. You can also create, list and revoke links under **Settings, Security**, in the **Sign-in and access** card. The API is `POST`, `GET` and `DELETE` on `/api/v1/auth/login-links`.

## From the server host

When the CLI is not signed in, for example on a fresh box or after a lockout, run the server binary on the host itself as root or the service user:

```bash
sudo levelrail login-link                          # the setup admin
sudo levelrail login-link --user dev@example.com --ttl 2m --json
sudo levelrail login-link --url https://dash.example.com    # where the link should point
```

Reading the data directory is the authority, the same as `approve-signin` and `recover-admin`, so no session or token is needed. The link uses `--url` when given, else the saved dashboard URL, else the server's listen address when it is loopback (127.0.0.1, ::1 or localhost), else the address `setup-token` prints. A plain http link to a public address is still printed, with a warning on stderr and `insecure_url: true` in JSON. It is audited with actor `host`, its lifetime is capped by `auth.login_link_ttl_seconds` and never exceeds 15 minutes, and it is refused while the instance is under emergency lock.

For the private instance that `levelrail-cli dev` runs, `levelrail-cli dev login-link` does the same against its data directory and prints a link to the local dashboard.

Open the link, check the account it names and select the button to sign in. Opening the page alone does not use the link, so chat and mail previewers cannot consume it.

## What protects a link

- It works once. Two attempts at the same moment give one sign-in.
- It expires after 5 minutes by default. `auth.login_link_ttl_seconds` accepts 30 to 900 seconds, and `--ttl` can only shorten it.
- The secret sits after `#` in the URL, so it does not reach proxy or access logs. The server stores only a hash.
- Only an instance admin, or someone with root or service-user access on the server host, can make a link. Read only, agent and non-admin tokens are refused.
- The session has the rights of the account it signs in to, no more. A session started by a link cannot make another link.
- A link cannot target an instance admin other than the person making it.
- An account that must change its password gets no link until it has.
- Disabling a user, resetting a password or locking the instance revokes outstanding links.
- Making, using, failing and revoking a link are written to the audit log, without the secret.

## Other sign-in rules still apply

- An account with two-factor authentication is still asked for its code after the link.
- An account that must use single sign-on gets no link. The instance root account keeps its existing exemption.
- If your instance requires two-factor enrolment, the session is held to it as usual.
- A link skips new-device approval: an admin vouching for the person replaces it. It does not mark the browser as a trusted device.
- When a second factor is asked, the link checks run again as the code is entered.

<Warning>
A link session cannot make another link directly, but it is a full session for that account. It can create API tokens, add a passkey or change other sign-in methods, and what it creates keeps working after the link and can be used to make links. Share a link only with the person it is for.
</Warning>

Over plain HTTP on a non-loopback address, anyone on the network path can read the link when it is redeemed. The CLI and the dashboard warn about this. Use HTTPS or an SSH tunnel.

## Turn it off

Switch off **auth.login_link_enabled** in the same dashboard card, or run:

```bash
levelrail-cli settings runtime set auth.login_link_enabled false
```

Outstanding links stop working while the setting is off.
