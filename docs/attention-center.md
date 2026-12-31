---
title: "Attention center"
description: "How the dashboard surfaces what waits on an operator: CLI login approvals, deploy approvals, expiring tokens, failed data copies, overdue backups and renewals."
"og:url": "https://docs.levelrail.com/attention-center"
---

Some states block on a person and used to be visible only if you went looking. The attention center puts them in one place: the banner and bell in the dashboard header, the [Status page](/status-page), `levelrail-cli attention`, and the MCP `get_attention` tool.

## What shows up

| Item | Where it comes from | What to do |
| --- | --- | --- |
| CLI login waiting | `levelrail-cli auth login --device` | Compare the code, then approve or deny |
| CLI login expired or denied | A login nobody approved in time, or that was denied | Start over from the terminal, or dismiss |
| Deploy approval pending | A deploy into a protected environment | Open Approvals |
| API token expiring or expired | A token with an expiry inside the window | Create a replacement and revoke the old one |
| Data copy failed or stalled | The latest live data copy into a managed database | Read the plain-language cause, fix it and retry |
| Backup overdue | A scheduled backup later than its schedule allows | Open the database and run a backup |
| Invitations waiting | Pending or expired, unaccepted invitations | Open Users and resend or revoke |
| Certificate renewal stalled | A certificate that should have renewed by now, with the CA's last error | Open Domains, read the CA error |
| Node needs to be re-enrolled | A node enrolled by an early beta whose key was made by the control plane. It works until its certificate expires, then cannot renew. Severity follows the time left, using `APP_NODE_CERT_EXPIRY_WARNING` and `APP_NODE_CERT_EXPIRY_CRITICAL`. It clears when the node re-enrolls. | Open the node and use **Re-enroll** (the item links straight to it) |
| Agent certificate renewal failing | A node certificate in its warning or critical window. The item carries the agent's last renewal error (shortened, never key material) and the next retry time. | Read the error, fix the node or network, or renew now |
| Node joined but never connected | An enrolled node whose agent never reported in | Check the agent logs and network path |
| Scheduled deploy missed or failed | The newest due scheduled deploy of an app did not ship. Clears after a later run or deploy succeeds. | Retry it or schedule it again |
| Scheduled work failing | The last run of a recurring deploy, rebuild, restart, stop or start failed. Clears on the next good run; deploys and rebuilds also clear after a later deploy succeeds. | Read the reason, fix it and run it again |
| Image auto update cannot check | An app with auto update on whose last registry check failed. Clears on the next good check. | Check the image reference and registry login |
| Scheduled restore point not completed | The newest scheduled restore point of a project failed or only partly captured, for example with no backup target. Clears on a newer good point. | Open the project |
| Smoke checks failed | The running release failed its smoke checks. Clears when a manual run passes or another release ships. | Read the checks and roll back if needed |
| Rolled back automatically | A release was rolled back after a crash loop. Clears on the next deploy. | Fix the cause and ship again |
| Pipeline failed | An unattended pipeline run failed and none has passed since | Open the run, then run it again |
| Builds not going live | Publishing is locked and finished builds are waiting | Publish the newest build or unlock publishing |
| Stack apply failed | The newest revision of a stack failed or half applied | Apply a fix or roll back |
| Stack Git sync failed or pending | A sync failed, or holds a plan that has not been applied | Open the stack |
| Stack waiting for approval | A revision waits for approval | Review the plan, then approve or reject |
| Git and live settings disagree | An app's live settings differ from the file exported to Git | Export again or apply the file |
| Server operating system support ending | A server's operating system stopped, or is about to stop, getting security fixes (root only) | Plan an upgrade or move the apps |
| Server waiting for a reboot | The last upgrade of a server still needs a reboot (root only) | Drain it if it runs apps, then reboot |
| Leftover tunnel address | A tunnel hostname that nothing here serves (root only) | Remove it on the tunnel page |
| Log shipping failing | Point-in-time recovery or oplog shipping of a database has failed for longer than `APP_ATTENTION_WAL_SHIP_GRACE` (default 15m), so recent changes are not in the backup target. Clears after the next successful pass. | Check the PITR status, then fix the backup target or the database |
| Status webhook paused | A status page webhook paused itself after too many failed deliveries (instance admins only) | Fix the receiver, then resume the webhook |
| Commit statuses not posted | The newest commit status posts of an app all failed, at least `APP_ATTENTION_FORGE_STATUS_FAILURES` in a row (default 3, at most 20). Rate limits are not counted. | Reconnect the git source or rotate its token so it may write commit statuses |
| Autoscaling stuck | An app's autoscaler has been unable to act (no metrics, no capacity or a failed scale) for longer than `APP_ATTENTION_AUTOSCALE_STUCK_AFTER` (default 15m) | Open the app's autoscaling and fix the cause named in the item |
| Sleep schedule failing | The last scheduled sleep or wake of an app failed | Read the last result and fix the cause |
| Stack auto update failed | An automatic update of a Compose stack app failed | Open the app and check the update result |
| Bucket webhook failing | The last delivery to a bucket webhook failed | Fix the receiver, then resend the failed deliveries |
| Auto promote failed | The last auto promote of an app failed | Read the reason and promote again |
| Backups paused | A backup schedule is paused. The row names the last successful backup. | Resume the schedule |
| Backup target failing | A backup target failed its last connection test | Open the backup targets, fix the access keys or address and test it |
| Load balancer backend down | A backend of a load balancer is down | Open the load balancer and check the backend |
| Monitor blocked | A monitor's target resolves only to private addresses | Change the target of the monitor |
| Monitor paused | A monitor is paused (informational) | Resume it |
| Redis close to its memory limit | Used memory is above the warning share of `maxmemory` | Raise the limit or free keys |
| Scheduled task turned off | A scheduled task of an app is disabled (informational) | Enable the task, or leave it off |
| Git webhook never delivered | No delivery has arrived since the repository was connected | Add the webhook on the git provider with the values from the source page, or register it again |

Existing items (failing apps, failed deploys, offline nodes, disk pressure, expiring certificates, doctor warnings, updates) appear in the same list. Items that wait on a person sort ahead of other warnings, critical items always come first, and informational items (resolved logins) come last.

Every item has a stable id, a severity (`critical`, `warning` or `info`), a one-line title, a next action and a dashboard link. A token only receives the items its abilities allow, so a read-only token gets a shorter list instead of an error.

## Fix from the Status page

Some rows on the Status page have a button that acts without leaving the page. The link to the related page stays next to it.

| Item | Button |
| --- | --- |
| Interrupted deploy | **Deploy again** |
| Paused build queue | **Resume** |
| Failing scheduled task | **Run again** |
| Plugin down | **Restart** |
| Apps behind their base image | **Rebuild all** |
| Failing notification channel | **Send test** |
| Domain in maintenance for a long time | **End maintenance** (asks you to confirm) |
| Unprotected backups | **Protect all** |
| Agent out of date | **Update agent** (asks you to confirm) |
| Overdue database backup | **Back up now** |
| Failed app, volume or mail backup | **Back up now** |
| Failed restore drill | **Run drill again** |
| Failed pipeline | **Run again** |
| Event webhook with failed events | **Resend failed** |
| Secret rotation due, or its restart failed | **Rotate now** or **Retry restart** (asks you to confirm) |
| Git token expiring | **Rotate token** |
| Resource advice | **Review and apply** |
| Low disk space | **Free space now** (asks you to confirm) |
| Agent certificate | **Renew certificate** |
| Offline server that can be woken | **Wake** |
| Domain certificate | **Renew now** |
| Domain certificate request failed | **Request again** |
| Database security patches available | **Apply patches** (asks you to confirm; each database is backed up, upgraded and restarted) |
| App connected at a broken address | **Fix address** |
| Server drain stopped part way | **Uncordon** or **Drain again** |
| Failed Levelrail upgrade | **Retry** (asks you to confirm) |
| Database indexes need a rebuild | **Rebuild indexes** |
| Broken read copy | **Recreate copy** (asks you to confirm) |
| Expired API tokens | **Remove expired** (asks you to confirm) |
| Backups never restore tested | **Run restore tests** |
| `security.txt` about to expire | **Extend one year** (not for a PGP signed file, sign and save a new copy) |
| Rejected Git webhook | **Rotate secret** |
| Stack sync failed or waiting | **Check Git again** |
| Plugin source failing | **Check source again** |
| Errors after a deploy | **Roll back** (restores the saved config as well as the image) |
| Server running out of room | **Open server** |
| Paused backups | **Resume backups** |
| Paused monitor | **Resume monitor** |
| Disabled scheduled task | **Enable task** |

Buttons are hidden when your account lacks the ability the action needs.

## Fix from the terminal

`levelrail-cli attention` prints a command for each item. `levelrail-cli attention fix <id>` acts on these, and `--dry-run` shows what would happen:

| Item | What `attention fix` does |
| --- | --- |
| Failed deploy | Retries it |
| Overdue backup, failed restore drill, failing scheduled task | Starts the backup, drill or run |
| Doctor or disk check | Applies the safe automatic fix, when there is one |
| Domain in maintenance for a long time | Shows the current page text, then turns maintenance off with `--yes` |
| Apps behind their base image | Previews the rebuild, then rebuilds those apps with `--yes`. Protected, frozen and compose apps are skipped |
| Agent certificate | Asks a connected server to renew. For an offline, expired or revoked one it prints the re-enroll command |
| Agent out of date | Changes nothing. It shows why the update waits. Holds, maintenance windows and rollout waves stay in place |
| Env changed, not live yet | Restarts the app to apply the saved changes, with `--yes`. Does nothing when nothing is pending |
| Interrupted deploy, missed image schedule | Shows the current and new image, then deploys with `--yes`. Approval and protected environments still apply |
| Failed preview | Redeploys the failed previews with `--yes` |
| Failed pipeline, failed service backup, plugin source | Runs the pipeline again, starts the backup or refreshes the source, with `--yes` |
| Stack sync failed or pending | Reads Git again with `--yes` and never applies. Stacks that apply on their own are left alone |
| Paused monitor, paused backup schedule | Resumes it, with `--yes` |
| Disabled scheduled task | Enables it, with `--yes`. A task that needs the root ability is refused without it |
| Failing bucket webhook | Queues the failed deliveries again |
| Failing sleep schedule | Runs the action that failed (sleep or wake) again, with `--yes` |
| New errors after a deploy | Rolls back to the previous release, with `--yes`. A protected environment asks separately |

`attention fix --all` runs none of the last five rows.

A disk or orphaned Docker data cleanup deletes data, so `attention fix <id>` asks first, or needs `--yes`, and `attention fix --all` never runs it.

Other items print the command to read or act on them. Three kinds have no command:

- **CLI login waiting:** only a person signed in to the dashboard can approve it.
- **Rotated tokens not revoked:** the error is on the Status page.
- **Git host unreachable:** nothing to run, queued pushes retry when the host answers.

## Approving a CLI login

A pending login raises a banner on every page of the dashboard with the code, where the request came from, the device name, and a countdown. The banner cannot be dismissed. It goes away when the login is approved, denied, or expires (10 minutes by default, `APP_DEVICE_CODE_TTL`).

1. Look at the terminal that ran `levelrail-cli auth login --device`.
2. Click **Review and approve**. The code is shown large.
3. Click **The codes match, approve** only if it is exactly the code in your terminal.

Approval is never automatic and never a single click. If the requesting IP address differs from the IP your browser session uses, the banner and dialog show a warning. Only approve a login you started.

Only a person signed in to the dashboard can approve or deny. API tokens, the CLI and the MCP server cannot, so an AI agent that starts a login has to ask you to approve it.

## Expired and denied logins

When a login expires or is denied it stays visible for 24 hours (`APP_ATTENTION_RESOLVED_WINDOW`) as an informational strip under the banner, in the bell and on the Status page. Each shows its state (waiting, expired, denied or approved), the requesting IP, the device name and how long ago it happened.

- **Start over** shows the command to run in your terminal to request a new login.
- **View audit entries** opens the audit log filtered to that one request.
- The cross **dismisses** the item for you only. Dismissal is stored on the server, so it survives a reload and applies on your other devices. It never edits the audit log, and a new request is a new item that appears again.

A waiting login cannot be dismissed. Approved logins need no action and appear only in the audit log.

## Audit trail

Every state change writes exactly one audit entry with a stable action name, shown under **Settings > Audit log** with the **Device login** filter (`?action=device_login`):

| Action | Written when |
| --- | --- |
| `device_login.approved` | A signed-in operator approves |
| `device_login.denied` | A signed-in operator denies |
| `device_login.expired` | A pending request passes its time limit (actor `system`) |
| `device_login.dismissed` | A user dismisses an expired or denied item |

A background sweeper records expiry whether or not the CLI ever polls again. It is idempotent and safe across restarts: an expiry is claimed once in the same transaction that writes its audit entry. Entries carry the request id, never the code. Set the sweep interval with `APP_DEVICE_EXPIRY_SWEEP_INTERVAL` (default 30s) and how long resolved requests are kept with `APP_DEVICE_HISTORY_RETENTION` (default 30 days; audit entries follow the audit log retention instead).

## Sign-in codes and new browsers

When someone asks for a sign-in code for your account, or signs in with your password from a browser you have not trusted while you are signed in here, a banner appears on every page and the attention center lists one `login_code` or `login_approval` item for your account, with a count and the newest requester's IP address, browser and time. Items and the banner never carry the code: **Show code** fetches it on demand, and each reveal is audited. Approve or deny a new browser from the banner or from **Settings > Security**; approving asks you to type the number the waiting browser shows. The same requests are available from the terminal with `levelrail-cli auth code`. See [Identity and access](/identity-and-access#sign-in-with-a-code).

## Running the CLI through a tunnel or proxy

The link printed by `auth login --device` is built from the address the CLI actually reached, so it works behind an SSH tunnel, a reverse proxy, or a custom port. A few rules apply.

- `APP_DASHBOARD_URL`, when set, always wins.
- Otherwise the request's `Host` header is used.
- `X-Forwarded-Host` is honored only when the request arrives from a loopback address or one listed in `APP_INGRESS_TRUSTED_PROXIES`.

## For AI agents

`levelrail-cli auth login --device --json` prints one JSON line to stdout before it blocks:

```json
{"event":"device_login_pending","verification_url":"http://127.0.0.1:28080/settings/cli-access?user_code=ABCD-1234","user_code":"ABCD-1234","expires_in":600,"expires_at":"2026-10-09T12:10:00Z"}
```

Relay `verification_url` and `user_code` to the person. The final token resource follows on stdout once they approve.

## Get notified outside the dashboard

A channel can opt in to a notice when a CLI login is waiting, and separately when a pending login expires. Both are off by default.

```
levelrail-cli channels update <id> --name NAME --kind slack --notify-url URL --notify-device-login --notify-device-login-expired
```

You can also toggle both when editing a channel in the dashboard. A notice contains a link only, never the code. The link needs `APP_DASHBOARD_URL` (or `APP_PUBLIC_HOST`) to be set, and at most one notice of each kind is sent per minute.

## Warnings that reach you

The control plane checks the Status items on an interval and keeps a history. When a warning opens it sends one message, and one more when it clears. By default only critical warnings are sent, as a browser push to admins and an inbox entry.

Set this under Settings, Notification channels, Server warnings, or from the terminal with a root token:

```bash
levelrail-cli attention notify show
levelrail-cli attention notify set --min critical --channel ops
levelrail-cli attention history --open
```

- The API is `GET` and `PUT /api/v1/attention/delivery` (root) and `GET /api/v1/attention/history`.
- Only server wide channels can receive warnings. Project channels never do.
- A message carries the title, the cause, since when and a link. The link only opens the item: you sign in as usual and confirm any fix in the dashboard. Nothing runs from the message.
- A warning must stay gone for the clear hold before it counts as cleared. If a source cannot be read, nothing is marked cleared.
- Over the hourly message cap, the rest is folded into one summary.
- A silenced warning is recorded in history and not sent.
- The inbox gets only items a read only viewer may see. Items above that go by push and channel.
- History covers the warnings the server computes. Items the dashboard works out in the browser (such as a failing app or low disk) are covered by alert rules instead.
- The weekly summary lists how many warnings opened and cleared and which are still open.

The settings are the `attention.*` runtime settings.

### Scheduled work and channels

Failed scheduled deploys, rebuilds, restarts, stops, starts, scheduled tasks, scheduled SQL, restore points and image update checks are all warnings, not critical. They show on the Status page, but reach a channel only after you lower the threshold:

```bash
levelrail-cli attention notify set --min warning --channel ops
```

## Tuning

| Variable | Default | Meaning |
| --- | --- | --- |
| `APP_DEVICE_CODE_TTL` | `10m` | How long a login request stays approvable |
| `APP_DEVICE_EXPIRY_SWEEP_INTERVAL` | `30s` | How often expiry is recorded |
| `APP_ATTENTION_RESOLVED_WINDOW` | `24h` | How long expired and denied logins stay visible |
| `APP_DEVICE_HISTORY_RETENTION` | `720h` | How long resolved requests are kept |
| `APP_ATTENTION_TOKEN_WINDOW` | `168h` | Seeds the runtime setting `tokens.expiry_warning_days` (hours rounded up to whole days, 1 to 90) while nothing is stored. It is how far ahead token expiry is flagged, and how long after |
| `APP_ATTENTION_BACKUP_GRACE` | `6h` | Slack past a backup's expected interval before it is overdue |
| `APP_MAINTENANCE_ATTENTION_AFTER` | `4h` | How long a domain may stay in maintenance before it is raised as an item. Only domains of apps the caller can read are raised; a domain with no app needs the root ability. Maintenance mutes only down, DNS, certificate and request error or latency alerts, so CPU, memory, disk, restart and crash alerts still surface here |
| `APP_ATTENTION_SHORT_LIVED_CERT` | `168h` | Certificates valid for no longer than this are auto-renewed internal issuance and never raise an expiry item |
| `APP_ATTENTION_COPY_FAILURE_DAYS` | `14` | Days a failed data copy stays an incident before it moves to history |

## Incidents and recommendations

Every item has one of two classes, decided on the server. An incident is broken or about to break and needs action: failed deploys, crashloops, a real certificate that expired or whose renewal stalled, disk pressure, overdue backups, offline nodes, active sign-in threats. Only incidents appear in the dashboard's Needs attention list and in the header count.

A recommendation is setup or hardening advice: control plane [disaster recovery](/disaster-recovery) is off, the Docker [API guard](/docker-access) could move from audit to enforce, a new release is available, an agent is out of date, a database release is past end of life. These wait in the notification centre under Pending setup and hardening, where each can be snoozed for a day or dismissed. The dashboard shows them as a single line with a count.

Certificate expiry only becomes an incident for a certificate that is routed to an app or site, is not issued by the internal CA, and whose TLS is not terminated by a proxy. An auto-renewing ACME certificate counts only once it expired or its renewal stalled; an uploaded certificate counts from the start of the warning window.

## Failed data copies

A failed copy is an incident only while it is the latest attempt for that database. It drops off by itself when a restore into that database succeeded after it, when a newer attempt is running or has been verified, or when it is older than `APP_ATTENTION_COPY_FAILURE_DAYS`.

The item states the cause in one sentence with a fix hint, for example "The source database did not answer on 72.61.8.70:5432 in time. Check that it is reachable from this server (firewall, allowed IPs) and retry." Covered shapes: connection timeout, connection refused, host name not found, authentication failed, database does not exist, SSL required or refused, permission denied, out of disk space, target database not running, and a verification mismatch. The raw error is under **Technical details** in the dashboard and behind `--verbose` in `levelrail-cli migrate db-status`. It is never the default view, and passwords and connection strings are redacted before it leaves the server.

Each failed attempt can be snoozed for a day (remembered in this browser) or dismissed (remembered for your account). Both apply to that attempt only: a new failed attempt shows again.

## Security notes

- Starting a login is unauthenticated and rate limited per IP (`APP_DEVICE_START_RATE_PER_MINUTE`, default 6, `0` disables).
- Approve, deny and dismiss are session-only and pass the cross-origin check. The read endpoints (`/api/v1/auth/device/activity`, `/api/v1/attention/feed`, `/api/v1/auth/device/pending-summary`) never include a code.
- Codes never appear in logs, audit entries, notices or MCP output. The MCP server stays read-only and has no approve, deny or dismiss tool.
