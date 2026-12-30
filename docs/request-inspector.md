---
title: "Request inspector"
description: "Capture the requests hitting one app for a limited time, look at headers and bodies with secrets masked, and replay one against the same app."
"og:url": "https://docs.levelrail.com/request-inspector"
---

The request inspector shows the individual requests that reach an app through the ingress, for debugging a webhook or an API call. It is off until you start it for one app, and it stops by itself.

It is not the git webhook delivery log, and `apps requests <app>` without a verb still shows the traffic series.

## Use it

<img src="/assets/screenshots/app-requests-light.png" alt="Levelrail Requests tab listing the most recent requests through the edge with status, path and duration" className="block dark:hidden" />
<img src="/assets/screenshots/app-requests.png" alt="Levelrail Requests tab listing the most recent requests through the edge with status, path and duration" className="hidden dark:block" />

<img src="/assets/screenshots/app-request-capture-light.png" alt="Levelrail request capture running on an app, with recorded requests, their status and duration" className="block dark:hidden" />
<img src="/assets/screenshots/app-request-capture.png" alt="Levelrail request capture running on an app, with recorded requests, their status and duration" className="hidden dark:block" />

In the dashboard, open the app's Requests tab. The Request inspector card starts and stops a capture, lists the requests and opens each one with its masked headers and body, where you can also replay it.

```bash
levelrail-cli apps requests start web --for 15m
levelrail-cli apps requests list web
levelrail-cli apps requests show web 12
levelrail-cli apps requests replay web 12
levelrail-cli apps requests stop web
```

Put the app name right after the verb. Starting a running capture again extends it. When the time is up, recording stops. The captured requests stay readable for the retention time, or less if you run `stop`, the app is deleted or the control plane restarts.

For an app with several services, name one service (`<app>-<service>`).

## Forward to your machine

```bash
levelrail-cli apps requests forward web --to localhost:3000
```

Each new request is sent on to the local server until you press Ctrl+C or the capture ends. Only `localhost`, `127.0.0.1` and `::1` are accepted. A capture that this command started is stopped, and its requests discarded, on exit. The app still answers the original sender.

Masked values stay masked: masked headers are left out, so webhook signature checks fail on your machine. Upgrades and requests whose body was not stored whole are skipped. It needs the same access as `start` and `list`.

## What is recorded

Method, host, path, query, headers, the request body up to a size limit, the response status and the duration. The body is copied while the app reads it, so streaming and large uploads pass through unchanged. A body that is over the limit, or that the app did not read to the end, is marked truncated.

A websocket or other upgrade is listed without its data, as soon as the connection switches protocols. A long response is listed when it ends.

Requests are recorded before the app's sign-in and rate checks, so rejected requests appear too. Requests turned away by the instance [firewall](firewall), the platform's own health probes and traffic that does not pass this control plane's ingress are not recorded.

## Secrets

Records live in memory only. Nothing is written to disk or to logs.

Every view masks `Authorization`, `Proxy-Authorization`, `Cookie` and `Set-Cookie`, any header, query parameter, form field or JSON key with a secret looking name (token, secret, password, key, signature, session, code and similar), known secret values and bearer tokens in text. A body that cannot be masked reliably (compressed, binary, or JSON cut short) is left out with a note.

Masking works on names and known patterns. A secret under an ordinary name, or inside a URL path, can still show. Grant access accordingly.

## Replay

Replay sends the request again to the same hostname on the same ingress listener. You cannot choose a target and redirects are not followed. The response is returned with the same masking and a size limit.

The visitor's `Authorization` and `Cookie` headers are left out, so an app that needs them answers as to a signed-out visitor. The result names what was left out. To resend them, turn on the `request_inspector.replay_credentials` setting, which asks for confirmation. `Proxy-Authorization` is never resent. Secrets elsewhere in the request (query, body, other headers) are sent as captured.

The app receives an `X-Request-Replay` header. The request arrives from the control plane's own address, and client address headers (`X-Forwarded-For`, `X-Real-Ip`, `Cf-Connecting-Ip`, `True-Client-Ip`, `X-Client-Ip` and the ones in `APP_INGRESS_CLIENT_IP_HEADERS`) are removed.

A replay does not pass the geo or address rules the original client faced. A request that those rules blocked can reach the app when replayed, so look at the captured status before replaying.

A replay is refused when the body is truncated, for upgrade requests, when the ingress answered the request itself (a sign-in, rate, firewall, redirect or maintenance rule), and when the hostname no longer belongs to the app. Replaying can repeat side effects such as charges or emails.

## Access

| Action | Ability on the app |
| --- | --- |
| List and show | `read:sensitive` |
| Start, stop, replay | `write:sensitive` |

Start, stop and replay are written to the [audit log](audit-log). A replay carries the action `request_capture.replay`.

## Limits

These are runtime settings and apply without a restart.

| Setting | Default |
| --- | --- |
| `request_inspector.default_duration` | 15m |
| `request_inspector.max_duration` | 1h |
| `request_inspector.max_requests` (per app) | 100 |
| `request_inspector.max_body_bytes` | 65536 |
| `request_inspector.max_total_bytes` (all apps, requests in progress included) | 33554432 |
| `request_inspector.retention` | 15m |
| `request_inspector.replay_timeout` | 30s |
| `request_inspector.replay_max_bytes` | 65536 |
| `request_inspector.replay_credentials` | false |
