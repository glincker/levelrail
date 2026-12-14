---
title: "API getting started: your first call"
description: Point a client at your own control plane, check it is reachable, confirm who the token belongs to, and make the first authenticated call with curl, the CLI or the TypeScript SDK.
"og:url": "https://docs.levelrail.com/api-getting-started"
---

Every Levelrail instance serves its own REST API under `/api/v1`. There is no hosted API: you call the control plane you installed, and every request is authenticated with an API token. This guide makes the first calls. For the full route list, see the [API reference](/api-reference).

## Prerequisites

- **A control plane URL.** The address of your instance, for example `https://control-plane.example.com`.
- **An API token** with at least the `read` ability. Create one in the dashboard under **Settings > API tokens**, or follow [API authentication](/api-authentication).
- **One client.** `curl`, the [CLI](/install-the-cli), or Node 20 or newer with the TypeScript SDK built from `sdk/typescript` in the repository.

Set the two values once in your shell. Every example below reads them.

```sh
export LEVELRAIL_API_URL="https://control-plane.example.com"
export LEVELRAIL_TOKEN="<your token>"
```

## Steps

<Steps>
  <Step title="Check that the control plane is reachable">
    `GET /healthz` is public. It needs no token and returns `{"status":"ok"}` when the instance is up. Use it first, so a failure later is clearly an auth or path problem and not a network one.

    <Tabs>
      <Tab title="curl">
        ```sh
        curl -fsS "$LEVELRAIL_API_URL/healthz"
        ```
      </Tab>
      <Tab title="CLI">
        ```sh
        levelrail-cli auth whoami
        ```

        `auth whoami` also checks the connection. It exits non-zero when no usable login is found and prints the command to run next.
      </Tab>
      <Tab title="TypeScript SDK">
        ```ts
        import { Levelrail } from "./sdk/typescript/src/index.ts";

        const lr = new Levelrail({
          baseUrl: process.env.LEVELRAIL_API_URL,
          token: process.env.LEVELRAIL_TOKEN,
        });

        console.log(await lr.call("handleHealthz"));
        ```
      </Tab>
    </Tabs>
  </Step>
  <Step title="Confirm which principal the token belongs to">
    `GET /api/v1/auth/whoami` returns the identity behind the bearer token. Use it to confirm the token works and to see what it is allowed to do before you script anything against it.

    <Tabs>
      <Tab title="curl">
        ```sh
        curl -fsS \
          -H "Authorization: Bearer $LEVELRAIL_TOKEN" \
          "$LEVELRAIL_API_URL/api/v1/auth/whoami"
        ```
      </Tab>
      <Tab title="CLI">
        ```sh
        levelrail-cli auth whoami
        ```
      </Tab>
      <Tab title="TypeScript SDK">
        ```ts
        const me = await lr.call("handleWhoami");
        console.log(me);
        ```
      </Tab>
    </Tabs>
  </Step>
  <Step title="List your apps">
    `GET /api/v1/apps` returns the apps the token can see, as a JSON array. The full recipe, with the same call in all three clients, is in [API recipes](/api-recipes).

    <Tabs>
      <Tab title="curl">
        ```sh
        curl -fsS \
          -H "Authorization: Bearer $LEVELRAIL_TOKEN" \
          "$LEVELRAIL_API_URL/api/v1/apps"
        ```
      </Tab>
      <Tab title="CLI">
        ```sh
        levelrail-cli apps list --json
        ```
      </Tab>
      <Tab title="TypeScript SDK">
        ```ts
        const apps = await lr.apps.listApps();
        console.log(apps);
        ```
      </Tab>
    </Tabs>
  </Step>
</Steps>

## Read errors

An error response is JSON with the fields `error`, `code`, `message`, `fix` (when there is a suggested step) and `request_id`. Include `request_id` when you report a problem to the operator. Branch on the HTTP status first, then log the whole body.

<Note>
The TypeScript SDK throws its own error types for non-2xx responses and for network failures. Its README and the [SDKs](/sdks) page cover them.
</Note>

<Warning>
Treat the token like a password. Put it in an environment variable or a secret store, never in a repository, a shell history or a log line. If a token leaks, revoke it in **Settings > API tokens** and mint a new one.
</Warning>

## Next steps

- [API authentication](/api-authentication): create a scoped token, send it, and plan its expiry.
- [API recipes](/api-recipes): list apps, deploy, read domains and DNS records, and check health.
- [Developers](/developers): the three ways in (API, CLI and MCP server) and retries and paging.
- [API reference](/api-reference): every route, the ability it needs and its handler.
- [API explorer](/api-explorer): try the routes from the dashboard before you script them.
