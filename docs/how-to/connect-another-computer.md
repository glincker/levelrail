---
title: "Connect another computer"
description: Sign a laptop or a native app in to your Levelrail server, comparing its fingerprint first.
"og:url": "https://docs.levelrail.com/how-to/connect-another-computer"
---

## On the server

Open **Settings, CLI access**. The **Check the server identity** section shows the address, the
server fingerprint, the certificate state and a QR code of the address. None of it is a
credential. If it warns that no dashboard address is set, set one under **Settings, Ingress**
first.

The same values are available from `GET /api/v1/client/connect-info` to any signed-in caller.

## On the other computer

```sh
levelrail-cli connect https://panel.example.com
```

The command:

1. Shows the server fingerprint and asks you to compare it with the card.
2. Opens device sign-in. Approve it in the dashboard; you never type a password here.
3. Saves the token under a credentials profile and pins the server to it.

It asks for read access by default. Use `--access deploy` or `--access full` to ask for more;
approval never grants more than the approver holds.

The client then appears under **Settings, CLI access** with its profile and last use, where
you can revoke it.

## Internal certificates

If this computer does not trust the certificate, `connect` prints its SHA-256 and asks you to
compare it with the card. Without a terminal, pass the value from the card yourself:

```sh
levelrail-cli connect https://panel.lan --tls-fingerprint <sha256> --yes
```

An internal certificate is renewed within hours. After sign-in `connect` therefore reads the
server's internal CA over the confirmed connection and trusts certificates it signs, for this
address only, so renewals keep working. A certificate from another private issuer stays pinned
by itself, and `connect` says so: confirm it again after each renewal, or use a public certificate.

## When it stops

| Message | What to do |
| --- | --- |
| certificate mismatch | The server presented another certificate than the one you gave. Check the URL, DNS and any proxy before trying again. |
| certificate changed | Run the command in the message with the value from the card. The command does not print the new value, so that it is always compared. |
| profile is pinned to another server | The server was reinstalled or restored, or the URL now reaches a different one. Confirm which, then use `--reauth`, or another `--profile`. |

## Native apps

macOS and iOS apps can use the Swift package in `sdk/swift`. It follows the same steps and
reconnects after sleep without missing inbox items.
