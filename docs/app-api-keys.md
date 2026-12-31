---
title: "API keys for your apps"
tag: "Beta"
description: Require an API key on an app domain, with per key rate limits, daily quotas, rotation and usage counts, without changing the app.
"og:url": "https://docs.levelrail.com/app-api-keys"
---

Put a key in front of an app's domain. The ingress checks it on every request,
so the app needs no code for it.

This feature is in beta. It has not been run on a real host yet.

## What is covered

While a domain requires a key:

- Keys are accepted over HTTPS only. A request over plain HTTP gets 403.
- A missing, wrong, expired or revoked key gets 401.
- A key over its limit gets 429 with a `Retry-After` header.
- Browser preflight requests and health checks without a key are refused too.
- The key header is removed before the app sees the request. The app gets
  `X-Levelrail-Key-Id` and `X-Levelrail-Key-Name` instead.

The app's other domains, published host ports and project network traffic are
not covered. Wildcard domains cannot require keys. If TLS ends at a proxy in
front of the server, keys cannot be required; check them on that proxy.

## Dashboard

1. Open the app's domain settings and find the **API keys** row.
2. Click **Manage**, then **Create key**. Copy the key; it is shown once.
3. Click **Require a key**. Change the **Key header** first if the default
   `X-API-Key` does not suit your clients.

The same panel rotates and revokes keys and shows the last 14 days of usage.

## CLI

```bash
levelrail-cli domains api-keys create web api.example.com --name partner --rpm 120 --daily-quota 10000 --expires-in 720h
levelrail-cli domains api-keys require web api.example.com
levelrail-cli domains api-keys list web api.example.com
```

`require` refuses to close a domain that has no working key unless you pass
`--confirm`.

```bash
levelrail-cli domains api-keys rotate web api.example.com <key-id> --grace-hours 24
levelrail-cli domains api-keys revoke web api.example.com <key-id>
levelrail-cli domains api-keys usage web api.example.com <key-id> --days 30
levelrail-cli domains api-keys open web api.example.com
```

Rotating creates a new key, and the old one keeps working for the grace period.
Revoking stops a key at once. `open` stops requiring keys and keeps them.

## Call your app

```bash
curl -H "X-API-Key: $APP_KEY" https://api.example.com/
```

## Permissions

Reading the setting, the key list and usage needs `read` on the app. Turning the
requirement on or off and creating, rotating or revoking keys needs `root`.

## Settings

| Setting | Default | Meaning |
| --- | --- | --- |
| `ingress.app_keys.max_per_domain` | 100 | Most working keys on one domain (1 to 1000) |
| `ingress.app_keys.default_rpm` | 60 | Requests per minute for a key created without one |
| `ingress.app_keys.rotate_grace_hours` | 24 | How long a rotated key keeps working, 0 to 720 |
| `ingress.app_keys.flush_seconds` | 30 | How often usage counts are saved; unsaved counts are lost if the server stops abruptly |
| `ingress.app_keys.usage_retention_days` | 90 | How long daily usage is kept |
