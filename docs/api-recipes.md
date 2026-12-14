---
title: "API recipes: apps, deploys, domains, DNS and health"
description: Five working recipes for the Levelrail API (list apps, create and deploy an app, read domains, list DNS records, check health) with curl and CLI examples.
"og:url": "https://docs.levelrail.com/api-recipes"
---

Each recipe is a short task you can run against your own control plane. Each example uses the same route from curl and from the CLI. The routes and abilities come from the [API reference](/api-reference).

## Prerequisites

- **A control plane URL** in `LEVELRAIL_API_URL`, and **an API token** in `LEVELRAIL_TOKEN`. See [API getting started](/api-getting-started) and [API authentication](/api-authentication).
- **The ability each recipe needs.** Reads need `read`. Creating an app needs `write`. Starting a deploy needs `deploy`.
- **For the CLI tabs**, `levelrail-cli`, which reads `LEVELRAIL_API_URL` and `LEVELRAIL_TOKEN` as well. The Go and Python clients in the repository are covered on the [SDKs](/sdks) page.

## Recipes

<Steps>
  <Step title="List apps">
    `GET /api/v1/apps` returns the apps the token can see, as a JSON array.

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
  <Step title="Create and deploy an app">
    `POST /api/v1/apps` creates the app and queues its first deploy in one call. Send an `Idempotency-Key` header so a retried request does not create the app twice. A successful create returns `201`. The JSON body takes these fields:

    | Field | Required | Notes |
    | --- | --- | --- |
    | `name` | yes | The app name. Create applies stricter name rules than update. |
    | `image` | yes | The image to run, such as `nginx:1.27`. |
    | `port` | yes | Container port, 1 to 65535. It may be left out only when `published_ports` is set and no `domains` are given. |
    | `env` | no | Map of environment variable names to values. |
    | `domains` | no | List of hostnames. |
    | `registry_credential` | no | Name of a stored registry credential, for a private image. |
    | `project_id`, `environment_id` | no | Place the app in a project or environment. |

    Other optional fields exist, such as `host_port`, `bind_address`, `replicas` and `resources`. See the `POST /api/v1/apps` entry in the [API reference](/api-reference) for the rest.

    Then wait for the deploy. `GET /api/v1/apps/{name}/status` returns the app's reconcile `conditions` and the newest deploy's `outcome`, so a script can poll one route. It needs `read`.

    <Tabs>
      <Tab title="curl">
        ```sh
        curl -fsS -X POST \
          -H "Authorization: Bearer $LEVELRAIL_TOKEN" \
          -H "Content-Type: application/json" \
          -H "Idempotency-Key: $(uuidgen)" \
          -d '{"name":"web","image":"nginx:1.27","port":80}' \
          "$LEVELRAIL_API_URL/api/v1/apps"

        curl -fsS \
          -H "Authorization: Bearer $LEVELRAIL_TOKEN" \
          "$LEVELRAIL_API_URL/api/v1/apps/web/status"
        ```
      </Tab>
      <Tab title="CLI">
        ```sh
        levelrail-cli apps create --name web --image nginx:1.27 --port 80
        levelrail-cli apps deploys wait web
        ```

        `apps deploys wait <name> [deploy-id]` blocks until that deploy reaches a final state. The deploy id is optional. Pass `--timeout` to change how long the wait runs (default `10m`).
      </Tab>
    </Tabs>
  </Step>
  <Step title="Read domains">
    `GET /api/v1/domains` returns the domains on your instance, one row per domain. It needs `read`. Filter with `?source=all` (the default), `?source=levelrail` or `?source=cloudflare`. Any other value returns `400` with the code `invalid_source`.

    <Tabs>
      <Tab title="curl">
        ```sh
        curl -fsS \
          -H "Authorization: Bearer $LEVELRAIL_TOKEN" \
          "$LEVELRAIL_API_URL/api/v1/domains?source=levelrail"
        ```
      </Tab>
      <Tab title="CLI">
        ```sh
        levelrail-cli domains list
        ```

        The CLI has no `--source` flag for `domains list`, so use the API when you need the filter.
      </Tab>
    </Tabs>

  </Step>
  <Step title="List DNS records">
    `GET /api/v1/dns/zones/{zone}/records` lists the records in one zone, where `{zone}` is either the zone id or the zone name. The server lists the zones of the chosen DNS provider and matches `{zone}` against each zone's id exactly, or against its name after normalizing the domain, so `example.com` works. An unknown zone returns `404`. It takes the optional filters `type` and `search` (`q` is accepted as an alias for `search`), the paging fields `limit` and `cursor`, the `source` filter described above, and `provider` to pick a connected DNS provider (the first connected one is used when you omit it). Each record carries `source` and `read_only`. Pass `next_cursor` back as `cursor` to read the next page.

    Find your zone names first with `levelrail-cli dns zones list`. The call needs `read`.

    <Tabs>
      <Tab title="curl">
        ```sh
        curl -fsS \
          -H "Authorization: Bearer $LEVELRAIL_TOKEN" \
          "$LEVELRAIL_API_URL/api/v1/dns/zones/example.com/records?type=A"
        ```
      </Tab>
      <Tab title="CLI">
        ```sh
        levelrail-cli dns records list example.com --type A
        ```
      </Tab>
    </Tabs>
  </Step>
  <Step title="Check health">
    Check two things. The control plane answers at `GET /healthz`, which is public and needs no token. An app's status is on `GET /api/v1/apps/{name}/status`, which needs `read`.

    <Tabs>
      <Tab title="curl">
        ```sh
        curl -fsS "$LEVELRAIL_API_URL/healthz"

        curl -fsS \
          -H "Authorization: Bearer $LEVELRAIL_TOKEN" \
          "$LEVELRAIL_API_URL/api/v1/apps/web/status"
        ```
      </Tab>
      <Tab title="CLI">
        ```sh
        levelrail-cli apps status web
        ```
      </Tab>
    </Tabs>
  </Step>
</Steps>

<Warning>
When a call is refused, check the ability column for that route in the [API reference](/api-reference). The fix is a token that holds the ability, not a retry.
</Warning>

## Next steps

- [API getting started](/api-getting-started): the base URL, the first call and error bodies.
- [API authentication](/api-authentication): create a scoped token with only the abilities these recipes need.
- [API reference](/api-reference): every route, grouped by resource, with the ability it needs.
- [SDKs](/sdks): the Go and Python clients in the repository, with pagination and streaming helpers.
- [Deploying apps](/deploying-apps): the same deploy flow from the dashboard and CLI, including rollback.
- [DNS zones](/dns-zones) and [Domains](/domains): the pages behind the DNS and domain recipes.
