---
title: "Tracing"
description: Receive OpenTelemetry traces from your apps, keep them on the node and read them as a waterfall in the dashboard.
"og:url": "https://docs.levelrail.com/tracing"
---

Your apps send spans to the control plane over OTLP/HTTP, and the dashboard shows each trace as a waterfall next to the app's logs and metrics. Nothing is shipped anywhere else, and nothing is stored until you turn tracing on for an app.

## Turn it on with one switch

In the dashboard, open the app, then **Observe, Traces**. The card shows a preview of what will be set, then one switch applies it. Or:

```bash
levelrail-cli apps tracing preview web
levelrail-cli apps tracing on web
```

Turning it on:

1. writes the variables below as app env, with the header (which carries the ingest key) as an app secret
2. creates an ingest key if the app has none, and reuses an existing one
3. redeploys the current image, through the same gates as any deploy

| Variable | Value |
| --- | --- |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | `https://cp.example.com/api/v1/otlp` |
| `OTEL_EXPORTER_OTLP_PROTOCOL` | `http/protobuf` |
| `OTEL_EXPORTER_OTLP_HEADERS` | `Authorization=Bearer <key>` (secret) |
| `OTEL_SERVICE_NAME` | the app name |
| `OTEL_DENO` | `true`, only for Deno |

A variable the app already gets from anywhere (app env, secret, vault reference, linked database or bucket, or organization, project and environment shared env) is left alone. If an exporter endpoint or header variable is already set, the switch refuses to turn on, so neither your credential nor the ingest key is sent to the wrong place. A `grpc` protocol, a static site and an environment that only accepts secret references also block it. Variables baked into the image are not visible to the control plane.

The endpoint host is the one you used to reach the control plane. If your containers reach it under another name, pass it: `--endpoint http://cp.internal:8080/api/v1/otlp`.

### Permissions

The preview needs read access to the app. Turning the switch on or off needs both `write:sensitive` and `deploy`. A protected app refuses it. In a protected environment pass `--confirm`: the variables are saved and the redeploy waits for a deploy approval. If the redeploy is refused (freeze, policy, a running deploy), the variables are put back.

### Turn it off

```bash
levelrail-cli apps tracing off web
```

This removes only the variables the switch wrote and that still hold the value it wrote, removes the ingest key if the switch created it, and redeploys. Anything you changed afterwards stays and is listed in the result.

### Have spans arrived

Once on, the card and `apps tracing preview web` say whether any span has been received since the switch was turned on. If none, send a request through the app first.

## Which runtimes need an SDK

Environment variables only configure an exporter. Something in the app has to create the spans.

| Runtime | With the switch alone |
| --- | --- |
| Deno 2.4 or newer | Traced automatically through `OTEL_DENO=true` |
| Node.js | Needs a package, for example `@opentelemetry/auto-instrumentations-node` loaded with `NODE_OPTIONS`. The switch does not set `NODE_OPTIONS`: without the package the app would not start |
| Python | Needs `opentelemetry-distro` and the OTLP exporter, and the start command wrapped in `opentelemetry-instrument` |
| Java | Needs the OpenTelemetry Java agent jar in the image (then set `JAVA_TOOL_OPTIONS`), or an SDK |
| .NET | Needs the OpenTelemetry packages or the automatic instrumentation files in the image |
| Go, Rust, Ruby, PHP, Bun, Elixir | Needs an SDK or extension in the app |

An app that already includes an SDK configured from the standard variables starts sending with the switch alone. The runtime is detected from the last build or an official base image name, and `--runtime` overrides it.

## Set it up by hand

To manage the variables yourself, create only the key:

```bash
levelrail-cli apps tracing enable web
```

You get an ingest key and the environment variables. The key is shown once:

```
OTEL_EXPORTER_OTLP_ENDPOINT=https://cp.example.com/api/v1/otlp
OTEL_EXPORTER_OTLP_HEADERS=Authorization=Bearer <key>
OTEL_SERVICE_NAME=web
```

Set them on the app, redeploy, and use any OpenTelemetry SDK with its OTLP/HTTP exporter (`http/protobuf` or `http/json`). gRPC is not accepted on this endpoint.

## What is stored

| Field | Source |
| --- | --- |
| Trace and span ids, parent | The span |
| Name, kind, start and end time | The span |
| Status and message | The span (`error` marks the trace as failed) |
| Attributes | The span's attributes, plus `service.name` from the resource. Values are cut at 1 KiB |

Spans belong to the app whose key sent them, whatever `service.name` says. One export may carry up to 5000 spans and 8 MiB (after gzip). Spans age out with the logs retention window, `APP_LOGS_RETENTION`. Trace list page sizes are the live settings `telemetry.traces_list_default` and `telemetry.traces_list_max` (`APP_TRACES_LIST_DEFAULT`, `APP_TRACES_LIST_MAX`).

## Read them

- **Dashboard**: Observe, Traces lists traces newest first, filters by window, minimum duration and errors only, and opens a waterfall. Click a span to see its attributes and jump to the app's logs around that time. The filters and the open trace are in the URL (`?trace=<id>&errors=true&min=250&window=360`), so a link reproduces the view. Searching the command palette for "traces" and an app name opens its Traces tab.
- **CLI**: `levelrail-cli apps traces list web --errors --min-ms 250 --since 6h`, then `levelrail-cli apps traces show web <trace-id> --attrs` (alias of `get`) for the tree with span attributes.
- **API**: `GET /api/v1/apps/{name}/traces` and `GET /api/v1/apps/{name}/traces/{id}`. The switch is `GET`, `POST` and `DELETE /api/v1/apps/{name}/tracing/switch`.

## Keys

| Action | Command |
| --- | --- |
| Switch on or off (variables and redeploy) | `levelrail-cli apps tracing on <app>`, `levelrail-cli apps tracing off <app>` |
| Create or rotate | `levelrail-cli apps tracing enable <app>` |
| Check | `levelrail-cli apps tracing status <app>` |
| Turn off | `levelrail-cli apps tracing disable <app>` |

Rotating the key of a switched on app leaves its header stale. The card says so, and turning it on again updates the variable.

A key works for exactly one app and can only write spans. It is stored encrypted, a rotation takes effect within a minute, and turning tracing off makes the app's exporter get `401`.

## Limits

- Traces only. Logs and metrics are exported with [data export](data-export.md).
- Spans are stored on the control plane node, not federated across agents yet.
- There is no sampling on this side: set a sampler in the SDK if volume is high.

## Troubleshooting

### The exporter gets 401

The key is wrong, was rotated or tracing was turned off. Run `levelrail-cli apps tracing enable <app>` and set the new header.

### The exporter gets 415 or 400

The endpoint only accepts OTLP over HTTP with protobuf or JSON. Set `OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf`, not `grpc`.

### Traces list is empty

Widen the window, check the app is sending (`OTEL_EXPORTER_OTLP_ENDPOINT` is set and the container was redeployed), and check the exporter is not failing on a network name the container cannot resolve.

## Edge requests and correlation ids

Every request through the edge gets an `X-Request-Id` and a W3C `traceparent`
header before it reaches your app. A value the client already sent is kept, so
an upstream proxy or browser SDK stays in the same trace. The request id is
also returned on the response.

The control plane keeps the most recent requests per app in memory (default
1000 per route, setting `telemetry.access_log_size`, seeded by `APP_ACCESS_LOG_SIZE`, `0` turns it off; a change applies within a second). A restart clears
them. Query strings and client addresses are never recorded.

```sh
levelrail-cli apps access web --slow-ms 500
levelrail-cli apps access web --min-status 500 --path /api
```

The same list is under **Requests** in the app's Observe menu and at
`GET /api/v1/apps/{name}/access` (`min_ms`, `min_status`, `path`, `since`,
`limit`). Each row carries the request id and trace id, so a slow request can
be matched to the span tree on the Traces page.
