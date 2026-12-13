---
title: "Credential broker"
description: "Let an app call an API without ever holding the key. A small proxy next to the app adds the header from a stored secret, only for the host you allow."
"og:url": "https://docs.levelrail.com/credential-broker"
---

An app that calls a paid or sensitive API normally carries the key in its environment, where a leaked log, a dependency or a prompt injection can read it. A credential broker keeps the key out of the app.

## How it works

- You add a route to an app: an https upstream, the header to set, and the name of a stored secret.
- A small proxy container joins the app's network namespace and listens on loopback only.
- The app gets a base URL for the proxy and a placeholder key. It sends plain requests to the proxy.
- The proxy sets the header with the secret and forwards the request to that upstream over its own TLS. Nothing else is reachable through it, and redirects are not followed.
- The real value is written into the proxy's memory-backed `/tmp` only. It is never in the app's environment, the container inspect output, the API or the logs. A rotated secret applies without a restart.

There is no TLS interception. A route to a different host, or an inbound header of the same name, is dropped.

## Set one up

```bash
levelrail-cli apps broker set my-app --route openai --upstream https://api.openai.com/v1 \
  --header Authorization --prefix "Bearer " --secret OPENAI_KEY \
  --base-url-env OPENAI_BASE_URL --key-env OPENAI_API_KEY
levelrail-cli apps broker list my-app
levelrail-cli apps broker remove my-app --route openai
```

The secret must already exist for the app, and must not also be one of its env secrets. If the app has an egress allowlist, the upstream host is allowed automatically.

## Settings

| Setting | Default | Meaning |
| --- | --- | --- |
| `egress.broker_image` | this build's image | Image the proxy runs from. |
| `egress.broker_port` | `18400` | Loopback port inside the app's namespace. |
| `egress.broker_memory_mib` | `384` | Memory limit of the proxy in MiB. Applies live and recreates the proxy. |

Routes need the write sensitive ability on the app. Changes are audited. Removing the last route removes the proxy and the app gets plain behavior back.
