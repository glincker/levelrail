---
title: "API getting started: your first call"
description: Point a client at your own control plane, check it is reachable, confirm who the token belongs to, and make the first authenticated call with curl or the CLI.
"og:url": "https://docs.levelrail.com/api-getting-started"
---

Every Levelrail instance serves its own REST API under `/api/v1`. There is no hosted API: you call the control plane you installed, and every request is authenticated with an API token. This guide makes the first calls. For the full route list, see the [API reference](/api-reference).

Building an app against this API? Read [Client compatibility](/client-compatibility) for how to check what a server supports.

## Prerequisites

- **A control plane URL.** The address of your instance, for example `https://control-plane.example.com`.
- **An API token** with at least the `read` ability. Create one in the dashboard under **Settings > API tokens**, or follow [API authentication](/api-authentication).
- **One client.** `curl` or the [CLI](/install-the-cli). The Go and Python clients in the repository are covered on the [SDKs](/sdks) page; they are not published to a package registry.

Set the two values once in your shell. Every example below reads them, and the CLI reads the same two variables.

```sh
export LEVELRAIL_API_URL="https://control-plane.example.com"
export LEVELRAIL_TOKEN="<your token>"
```

## Steps

<Steps>
  <Step title="Check that the control plane is reachable">
    `GET /healthz` is public. It needs no token and returns `{"status":"ok"}` when the instance is up. Use it first, so a failure later is clearly an auth or path problem and not a network one.

    ```sh
    curl -fsS "$LEVELRAIL_API_URL/healthz"
    ```

    The CLI has no separate reachability check for this route. Its `auth whoami` call in the next step makes a live request to the control plane, so it fails if the instance cannot be reached.
  </Step>
  <Step title="Confirm which principal the token belongs to">
    `GET /api/v1/auth/whoami` returns the identity behind the bearer token as JSON with `kind`, `name`, `abilities` and `expires_at` (and `token_id` for a token). It needs a token with at least the `read` ability. Use it to confirm the token works and to see what it is allowed to do before you script anything against it.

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
    </Tabs>
  </Step>
  <Step title="List your apps">
    `GET /api/v1/apps` returns the apps the token can see, as a JSON array. It needs the `read` ability. More recipes are in [API recipes](/api-recipes).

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
    </Tabs>
  </Step>
</Steps>

## Read errors

An error response is JSON with `error`, `code` and `request_id`, plus `message` and `fix` on errors that have a suggested step. Include `request_id` when you report a problem to the operator. Branch on the HTTP status first, then log the whole body.

<Warning>
Treat the token like a password. Put it in an environment variable or a secret store, never in a repository, a shell history or a log line. If a token leaks, revoke it in **Settings > API tokens** and mint a new one.
</Warning>

## Next steps

- [API authentication](/api-authentication): create a scoped token, send it, and plan its expiry.
- [API recipes](/api-recipes): list apps, deploy, read domains and DNS records, and check health.
- [Developers](/developers): the three ways in (API, CLI and MCP server) and retries and paging.
- [API reference](/api-reference): every route, the ability it needs and its handler.
- [API explorer](/api-explorer): try the routes from the dashboard before you script them.
