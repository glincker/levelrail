---
title: "Event webhooks"
description: Push signed events to your own HTTPS endpoint when something changes, with retries, a dead letter state, a delivery log and one click replay.
"og:url": "https://docs.levelrail.com/event-webhooks"
---

Event webhooks tell your own systems when something changed on the control plane: an app was deployed, a user was added, a token was revoked. Each event is a signed JSON POST to an HTTPS endpoint you choose. Delivery is queued and runs in the background, so a slow or dead endpoint never slows an API request or a deploy.

For a continuous copy of the whole audit log to a SIEM, syslog server or bucket, use [Data export](/data-export). Event webhooks are for reacting to individual changes, and they keep a per-delivery log you can replay from.

## What triggers an event

Every successful change made through the API becomes one event, named `<resource>.<verb>`, for example `apps.create`, `apps.delete`, `apps.deploy`, `users.update`. Deleting a part of a resource (an app domain, environment variable or protection) is sent as `<resource>.update`, for example `apps.update`; `apps.delete` means the app itself was deleted. Failed requests and read requests produce no event. A subscription can list exact types, a family such as `apps.*`, or nothing to receive every event.

## Moves and drains

Node moves and drains run in the background, so they send their own events when they start and end, whether a person, a drain or a failure policy began them. Each is sent once per move or drain.

| Type | Sent when |
| --- | --- |
| `moves.started` | A move is recorded |
| `moves.finished` | A move ends; `status` is `succeeded` or `failed` |
| `moves.rolled_back` | A move failed and the resource went back to its source |
| `moves.canceled` | A canceled move gave the resource back to its source |
| `drains.started` | A node drain begins |
| `drains.finished` | A drain ends; `status` is `succeeded`, `partial` or `failed` |

`data` for a move holds `move_id`, `kind`, `resource`, `from_node_id`, `to_node_id`, `drain_id`, `stateful` and `status`. A drain holds `drain_id`, `node_id`, `target_node_id`, `status` and `blocked`, the number of resources it could not move. Error texts are not included: read them with the API.

The live change stream (`GET /api/v1/events/changes`) carries the same types to callers who may read the resource.

A control plane that stops between saving a state and queuing its event does not send that event.

## Deploy outcomes

`apps.deploy` only says that someone asked for a deploy. These events say how it ended, whether it came from the API, a git push or the control plane itself.

| Type | Sent when |
| --- | --- |
| `deploys.succeeded` | A release starts serving |
| `deploys.failed` | A build or rollout fails, or the post-deploy watch marks a release failed |
| `deploys.rolled_back` | The post-deploy watch rolled a release back automatically |

`data` holds `app`, `deploy_id`, `image`, `commit_sha`, `source` and `status`. A rollback also holds `rolled_back_to` and `reason`, a short code. Error texts, logs and environment values are not included. Each attempt sends one event per state, so a release that served and then failed the watch sends `deploys.succeeded`, then `deploys.failed`, then `deploys.rolled_back` if it was rolled back. Restarts, starts, stops, canaries and pipeline notify steps send none. An event lost when the control plane stops is not sent again.

## Server warnings

The warnings on the dashboard status page send an event when one opens and when it clears, so a receiver learns of a failed backup or a disk filling up without polling.

| Type | Sent when |
| --- | --- |
| `attention.opened` | A warning is first seen, or its silence ends while it still holds. Silenced warnings are not announced |
| `attention.cleared` | A warning that sent `attention.opened` has stayed gone for the clear hold time |

Subscribe to `attention.*` for both. `data` holds:

| Field | Meaning |
| --- | --- |
| `episode_id` | Same value on the opened and cleared events of one warning |
| `key` | Stable id of the condition |
| `kind` | Warning kind |
| `severity` | Severity of the warning |
| `subject` | The app, database, node or other resource it is about |
| `title` | One plain line |
| `detail` | More context, empty for kinds whose detail is not safe to send |
| `next_command` | A CLI next step, empty on cleared events and when only the dashboard can act |

Free text is redacted: URLs and recognized secrets are masked, and a `key` that would carry one is replaced by a hash. One sample round sends at most as many `attention.opened` events as the hourly warning message limit, worst first, and the rest follow in later rounds. Warnings are sampled on an interval, so an event can lag the condition. Advice items in the recommendations list send nothing.

The same list of types also includes `host.pressure` (the host memory or CPU pressure state changed) and `release_binding.retargeted` and `release_binding.unbound` (an app was pointed at another release, or unpinned).

## Incidents

| Type | Sent when |
| --- | --- |
| `incidents.opened` | An incident is created, or a resolved one reopens |
| `incidents.resolved` | A person or the control plane resolves an incident |

`data` holds `incident_id`, `source` and `path`, the API path of the incident. Titles, notes and log text are not included: read the incident with a token that may see it.

## Add a webhook

From **Settings, Event webhooks** in the dashboard, or:

```bash
levelrail-cli event-webhooks create --name siem --url https://hooks.example.com/levelrail --event 'apps.*,users.*'
```

The signing secret is printed once. It is stored encrypted and never returned by the API again. Lost it? Run `levelrail-cli event-webhooks rotate-secret <id>` to issue a new one.

The URL must be a public http(s) address. Internal addresses are refused unless `APP_EXPORT_ALLOW_PRIVATE_NETWORKS` is set. Creating webhooks needs a master key, because signing secrets are stored with envelope encryption.

**Edit** on a webhook changes it and keeps the signing secret and delivery log. The card shows the last delivery error.

## Payload

```json
{
  "id": "evt_9f2c1a...",
  "type": "apps.deploy",
  "created_at": "2026-10-14T09:30:00Z",
  "data": {
    "actor_type": "session",
    "actor_name": "admin",
    "method": "POST",
    "path": "/api/v1/apps/web/deploy",
    "status": 202,
    "audit_id": "aud_..."
  }
}
```

## Deploy notifications with release notes

A generic notification channel attached to an app (see [Notification channels](/alert-rules-and-channels#notification-channels)) receives its own deploy outcome JSON, separate from the signed events above. For a successful deploy into a production environment, or a completed promotion, it carries an optional `release_notes` field: the markdown generated for the commits since the previous successful deploy that recorded a commit.

```json
{ "app_name": "web", "image": "web:8b7d0e4", "succeeded": true, "attempt_id": "dep_9f2", "release_notes": "## web: 3f2a9c1 to 8b7d0e4\n\n### Features\n\n- add promotion preview (8b7d0e4)\n" }
```

The field is left out when there are no notes, the app has no connected git source, the range cannot be listed, or generation fails or times out. Generation never fails or blocks the deploy or the notification. `RELEASE_NOTES_MAX_BYTES` (default 4000) caps the field; longer notes end with `...(truncated)`. `RELEASE_NOTES_TIMEOUT_SECONDS` (default 5) bounds generation.

## Verify the signature

Every request carries these headers, with the brand short name as the prefix (shown here as `X-Brand`):

| Header | Value |
| --- | --- |
| `X-Brand-Event` | event type |
| `X-Brand-Event-Id` | event id, stable across retries and replays |
| `X-Brand-Timestamp` | Unix seconds, the same value as `t` in the signature |
| `X-Brand-Signature` | `t=<unix>,v1=<hex>` |

The signature is an HMAC-SHA256, keyed with the signing secret, over `"<t>.<raw body>"`. Recompute it over the raw bytes, compare in constant time, and reject timestamps older than a few minutes to stop replayed captures.

```python
import hmac, hashlib, time

def verify(secret: str, header: str, body: bytes, tolerance=300) -> bool:
    parts = dict(p.split("=", 1) for p in header.split(","))
    mac = hmac.new(secret.encode(), parts["t"].encode() + b"." + body, hashlib.sha256).hexdigest()
    fresh = abs(time.time() - int(parts["t"])) <= tolerance
    return fresh and hmac.compare_digest(mac, parts["v1"])
```

Node:

```js
import { createHmac, timingSafeEqual } from 'node:crypto'
function verify(secret, header, rawBody, toleranceSec = 300) {
  const p = Object.fromEntries(header.split(',').map((x) => x.trim().split('=')))
  if (Math.abs(Date.now() / 1000 - Number(p.t)) > toleranceSec) return false
  const want = createHmac('sha256', secret).update(`${p.t}.${rawBody}`).digest('hex')
  return want.length === p.v1.length && timingSafeEqual(Buffer.from(want), Buffer.from(p.v1))
}
```

Go:

```go
func verify(secret, header string, body []byte, now time.Time, tolerance time.Duration) bool {
	var ts, sig string
	for _, part := range strings.Split(header, ",") {
		k, v, _ := strings.Cut(strings.TrimSpace(part), "=")
		switch k {
		case "t":
			ts = v
		case "v1":
			sig = v
		}
	}
	unix, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || sig == "" {
		return false
	}
	got, err := hex.DecodeString(sig)
	if err != nil {
		return false
	}
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(ts + "."))
	m.Write(body)
	if !hmac.Equal(got, m.Sum(nil)) {
		return false
	}
	age := now.Sub(time.Unix(unix, 0))
	return age <= tolerance && age >= -tolerance
}
```

## Delivery, retries and the dead letter state

A delivery succeeds on any 2xx answer. Redirects are not followed, so use the receiver's final URL. Everything else is retried with exponential backoff, doubling from 30 seconds up to one hour, for up to 8 attempts. A 4xx answer other than 408 and 429 is treated as permanent and goes straight to `dead`, since retrying cannot fix it.

Delivery is at least once. If your endpoint accepts an event but the control plane fails to record that, the event is sent again with the same `X-Brand-Event-Id`, so deduplicate on it.

| State | Meaning |
| --- | --- |
| `pending` | waiting for the next attempt |
| `delivered` | the endpoint answered 2xx |
| `dead` | out of attempts or permanently rejected, replay it once the endpoint is fixed |

A webhook with dead deliveries is listed under needs attention (root users), with the count and the last error.

Each receiver is sent to on its own, up to 8 at once, so one that hangs does not hold up the others. If events arrive faster than they can be queued, the webhooks page shows how many were dropped since the server started. For a root user, `levelrail-cli event-webhooks list` prints the same count under the table.

## Test, inspect and replay

- **Send test** (`levelrail-cli event-webhooks test <id>`) sends a signed `webhook.test` event immediately and shows the HTTP status or the error.
- **Delivery log** (`levelrail-cli event-webhooks deliveries <id>`) lists each event with its state, attempts, last HTTP status and last error.
- **Replay** (`levelrail-cli event-webhooks replay <delivery-id>`) puts a delivery back in the queue with a fresh attempt budget. A delivery that is still queued is refused, and the same delivery can be replayed again only after `event_webhooks.replay_cooldown_seconds` (default 60).

Pause a webhook with `disable`. Disabled webhooks do not queue new events. Deliveries already queued, and ones you replay, are still sent.

### Resend failed events

In the dashboard, open a webhook's delivery log and choose **Resend failed events**. It lists the dead deliveries with their type, time and last error, and you can untick any, or keep only the last 24 hours.

- A test event goes first. If it fails, nothing is resent.
- Events are sent one at a time, oldest first. Each ends as delivered, failed with the receiver's status, or unclear. An unclear one is never sent again by itself, so check the log first.
- A delivery that was delivered or queued in the meantime is skipped.
- The run stops after several failures in a row, and when you leave the page.
- Only the latest 200 deliveries are read. Older failed events are not included.

Your endpoint may have processed an event before it was recorded as failed, so resending can repeat side effects. Old events also arrive late and out of order. Deduplicate on the event id.

## Tuning

| Variable | Default | Meaning |
| --- | --- | --- |
| `APP_EVENT_WEBHOOK_MAX_ATTEMPTS` | `8` | attempts before a delivery is dead lettered |
| `APP_EVENT_WEBHOOK_BACKOFF_BASE` | `30s` | wait before the first retry |
| `APP_EVENT_WEBHOOK_BACKOFF_MAX` | `1h` | cap on the retry wait |
| `APP_EVENT_WEBHOOK_TIMEOUT` | `10s` | per request timeout |
| `APP_EVENT_WEBHOOK_RETENTION` | `720h` | how long finished deliveries are kept |
| `APP_EVENT_WEBHOOK_QUEUE_SIZE` | `1024` | in memory buffer, events beyond it are dropped, never waited on |

## Limits

Apart from deploy outcomes, moves, drains and server warnings, most events are generated from audited API changes. Other changes made by the control plane itself are not events yet.
