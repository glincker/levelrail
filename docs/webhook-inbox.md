---
title: "Webhook inbox"
description: Accept signed webhooks for an app, keep them on the server, read them with secrets masked and replay them after a fix or an outage.
"og:url": "https://docs.levelrail.com/webhook-inbox"
---

The webhook inbox receives a sender's webhooks for one app, checks their signature and stores them. You can read a stored webhook and send it to the app again.

The inbox does not sit in front of the app. Senders must be pointed at the inbox URL. A webhook sent to the app's own address is not recorded.

## Turn it on

The inbox is off by default. An instance admin turns on the runtime setting `webhook_inbox.enabled`, or sets `APP_WEBHOOK_INBOX_ENABLED=true`. While it is off, you can list hooks but not create them or replay deliveries.

## Create a hook

In the dashboard, open the app, then its settings, and choose Webhook inbox. From the CLI:

```bash
levelrail-cli apps inbox create web github-events
```

The command prints the inbox URL and the generated secret once. Copy both into the sender. Neither can be read again.

| Mode | What the sender signs with | Secret |
| --- | --- | --- |
| `github` (default) | `X-Hub-Signature-256` | generated, or yours |
| `timestamped` | `X-Webhook-Timestamp` (Unix seconds) and `X-Webhook-Signature`, which is `sha256=` and the hex HMAC-SHA256 of `timestamp.body` | generated, or yours |
| `stripe` | `Stripe-Signature` | issued by Stripe |
| `slack` | `X-Slack-Signature` and `X-Slack-Request-Timestamp` | issued by Slack |
| `gitlab` | GitLab signing token (Standard Webhooks) | issued by GitLab |
| `standard-webhooks` | `Webhook-Id`, `Webhook-Timestamp`, `Webhook-Signature` | base64, usually starting with `whsec_` |

Unsigned webhooks are refused. A secret is 16 to 512 characters.

Pass a secret the sender issued with `--secret-file`:

```bash
levelrail-cli apps inbox create web payments --mode stripe --secret-file -
```

Stripe shows its signing secret only after you add the URL. Create the hook with a placeholder, add the URL in Stripe, then store the real secret:

```bash
levelrail-cli apps inbox update web HOOK_ID --secret-file -
```

## Read and replay

```bash
levelrail-cli apps inbox list web
levelrail-cli apps inbox deliveries web HOOK_ID
levelrail-cli apps inbox show web HOOK_ID DELIVERY_ID
levelrail-cli apps inbox replay web HOOK_ID DELIVERY_ID
```

Signatures and sensitive values are masked when you view a stored webhook. Reading a payload needs the permission to read sensitive data. A replay needs the deploy permission, asks for confirmation (`--yes` skips it) and may make the app repeat what it did the first time.

A replayed request carries `X-Webhook-Inbox-Delivery`, `X-Webhook-Inbox-Attempt`, `X-Webhook-Inbox-Timestamp` and `X-Webhook-Inbox-Signature`. Use the delivery id to ignore repeats.

A replay is refused while the inbox is off or the app is suspended or held.

## Manage hooks

```bash
levelrail-cli apps inbox disable web HOOK_ID
levelrail-cli apps inbox enable web HOOK_ID
levelrail-cli apps inbox delete web HOOK_ID
```

Deleting a hook also removes its stored webhooks, and its URL stops working.

## Default limits

| Limit | Default |
| --- | --- |
| Body size | 1 MiB |
| Header size | 32 KiB |
| Requests per minute | 120 per client address, 60 per hook |
| Waiting webhooks per app | 1000 |
| Delivered webhooks kept | 72 hours |
| Undelivered webhooks kept | 14 days |

An instance admin can change these in the runtime settings.
