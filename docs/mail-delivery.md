---
title: "Mail that does not arrive"
tag: "Experimental"
description: See why queued mail is stuck, fix DNS records, reverse name or port 25, then send it again or give up in one step.
"og:url": "https://docs.levelrail.com/mail-delivery"
---

<Note>Available only when the experimental mail module is on (`levelrail-cli settings beta-features set mail on`) and a mail app from the [mail-mox template](/mail-template) is running.</Note>

## See why mail is stuck

Open **Mail**, then the queue. The Delivery panel lists causes first. Or:

```bash
levelrail-cli mail delivery
```

Levelrail reads the answer of each receiving server and groups the stuck messages by cause. The original answer is one click away. Addresses and subjects are never shown.

| Cause | What helps |
| --- | --- |
| `port_blocked` | Ask your server host to open outgoing port 25 |
| `reverse_name` | Set the reverse DNS name where the server is hosted |
| `spf`, `dkim`, `dmarc` | Add or correct the DNS records |
| `block_list` | Ask the named list to remove the address |
| `greylisting`, `rate_limit` | Wait, the mail server tries again by itself |
| `unknown_address` | Check the address, or give up |
| `mailbox_full` | Wait, or give up |
| `certificate`, `unknown` | Read the answer |

## Check the setup

```bash
levelrail-cli mail delivery check
```

The check reads MX, SPF, DKIM and DMARC of your sending domains and the reverse name of the mail host. It also compares the DKIM key in DNS with the one the server signs with, and asks whether SPF allows the server's address. Domains with stuck mail are checked first. For port 25 it connects to the mail servers that queued mail is waiting for, and sends no message. Port 25 counts as blocked only when at least two of them do not answer in time and none can be reached. A result that could not be read is shown as not known, never as right or wrong. With a relay, port 25 and the reverse name are skipped.

For wrong or missing records, **Fix DNS records** plans only the records that are wrong and shows old and new values before anything is written. An existing SPF record keeps all its other senders. The CLI prints the matching [`mail dns plan`](/mail-dns) command. For the reverse name you get the exact value to set.

Block lists are asked only when you name them in `mail.delivery_block_lists`. Many lists have terms of use and refuse public DNS resolvers.

## Send again

```bash
levelrail-cli mail queue retry --cause reverse_name --wait 2m
```

This sends the stuck mail of one cause now. `--wait` reports how many messages left the queue and how many failed again. A message that left was delivered or went back to its sender.

Mail on hold stays on hold. The mail server gives up on a message after eight failed tries, and sending again uses one. Messages on their last try are left alone unless you pass `--include-last-try`. The same cause, and the same message, can be sent again once per `mail.delivery_retry_window_minutes`. After you fix the records of one domain, `--sender-domain example.com` sends only its mail. DNS changes can take time to spread.

## Give up

```bash
levelrail-cli mail queue drop --ids 12,13 --dry-run
levelrail-cli mail queue drop --ids 12,13
```

You see the messages first, then confirm with your password. If the queue changed in between, nothing happens and you get the new list. Each sender gets a failure notice.

## Watch

Levelrail reads the queue and the DNS records every `mail.delivery_watch_minutes`. An item appears under needs attention when mail is stuck longer than `mail.delivery_stuck_minutes`, when a record that was right is now wrong, when a wrong record belongs to a domain with stuck mail, or when the queue cannot be read.

## Settings

| Setting | Default |
| --- | --- |
| `mail.delivery_block_lists` | empty |
| `mail.delivery_check_cooldown_seconds` | 30 |
| `mail.delivery_check_domains` | 5 |
| `mail.delivery_connect_timeout_seconds` | 5 |
| `mail.delivery_queue_limit` | 200 |
| `mail.delivery_retry_window_minutes` | 15 |
| `mail.delivery_stuck_minutes` | 60 |
| `mail.delivery_watch_minutes` | 30, `0` turns it off |

## API

| Route | Ability |
| --- | --- |
| `GET /api/v1/mail/delivery` | `read:sensitive` |
| `POST /api/v1/mail/delivery/check` | `write:sensitive` |
| `POST /api/v1/mail/queue/retry` | `write:sensitive` |
| `POST /api/v1/mail/queue/drop` | `write:sensitive` plus step-up |

Agent tokens cannot use these routes. Every retry and give up is in the audit log with queue ids and receiving domains, never an address.
