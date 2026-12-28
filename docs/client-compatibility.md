---
title: "Client compatibility"
description: How a client learns what a Levelrail server supports, which client versions a server accepts, and what an app sees when it is too old.
"og:url": "https://docs.levelrail.com/client-compatibility"
---

This page covers native apps and other clients that talk to a Levelrail server over `/api/v1`.

## The rule

- A server accepts every client version unless its operator sets `APP_MIN_CLIENT_VERSION`, for example `2.1.0`. The default is unset.
- The server checks only requests that send an `X-Levelrail-Client-Version` header. A request without it is never refused, so `curl`, scripts and the CLI keep working.
- A header the server cannot read as `X.Y.Z` (such as `dev`) is accepted. Suffixes after a `-` or `+` are ignored.
- The supported window is therefore every version at or above the server's minimum. There is no upper limit.

## Ask the server first

`GET /api/v1/client-capabilities` needs a signed-in session or a token with the `read` ability. It is answered even to a client below the minimum.

```sh
curl -fsS -H "Authorization: Bearer $LEVELRAIL_TOKEN" \
  "$LEVELRAIL_API_URL/api/v1/client-capabilities"
```

| Field | Meaning |
| --- | --- |
| `version` | The server build. |
| `api_version` | The API version, `v1`. |
| `minimum_client` | The oldest client accepted, or empty for any. |
| `features` | Experimental features that are turned on. |

A server that predates this call answers `404`. Treat that as an older server and update it.

## When a client is too old

The server answers `426 Upgrade Required`:

```json
{
  "error": "this app is too old for this server: update to version 2.1.0 or later",
  "code": "client_too_old",
  "message": "this app is too old for this server: update to version 2.1.0 or later",
  "fix": { "id": "update_client", "label": "Update the app" }
}
```

Update the app. See also [Upgrade compatibility](/upgrade-compatibility) for server upgrades.
