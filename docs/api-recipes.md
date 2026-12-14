---
title: "API recipes: apps, deploys, domains, DNS and health"
description: Five working recipes for the Levelrail API (list apps, create and deploy an app, read domains, list DNS records, check health) with curl, CLI and TypeScript SDK examples.
"og:url": "https://docs.levelrail.com/api-recipes"
---

Each recipe is a short task you can run against your own control plane. Every example uses the same route in three clients, so you can pick the one your script already uses. The routes and abilities come from the [API reference](/api-reference).

## Prerequisites

- **A control plane URL** in `LEVELRAIL_API_URL`, and **an API token** in `LEVELRAIL_TOKEN`. See [API getting started](/api-getting-started) and [API authentication](/api-authentication).
- **The ability each recipe needs.** Reads need `read`. Creating an app needs `write`. Starting a deploy needs `deploy`.
- **For the SDK tabs**, the TypeScript SDK built from `sdk/typescript`. Construct the client once:

```ts
import { Levelrail } from "./sdk/typescript/src/index.ts";

const lr = new Levelrail({
  baseUrl: process.env.LEVELRAIL_API_URL,
  token: process.env.LEVELRAIL_TOKEN,
});
```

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
      <Tab title="TypeScript SDK">
        ```ts
        const apps = await lr.apps.listApps();
        console.log(apps);
        ```
      </Tab>
    </Tabs>
  </Step>
  <Step title="Create and deploy an app">
    `POST /api/v1/apps` creates the app and queues its first deploy in one call. Send an `Idempotency-Key` header so a retried request does not create the app twice. The spec leaves the request body open. The fields below are the ones the TypeScript SDK sends for an image app.

    Then wait for the deploy. `GET /api/v1/apps/{name}/status` returns the app's live status, health and latest deploy outcome, so a script can poll one route.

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

        The deploy id is optional. Pass `--timeout` to change how long the wait runs (default `10m`).
      </Tab>
      <Tab title="TypeScript SDK">
        ```ts
        await lr.apps.createApp(
          { body: { name: "web", image: "nginx:1.27", port: 80 } },
          { idempotencyKey: crypto.randomUUID() },
        );

        const deploy = await lr.waitForDeploy("web");
        console.log(deploy.id, deploy.outcome);
        ```

        `waitForDeploy` throws if the deploy ends in any state other than healthy, and if it runs out of time. Pass a deploy id as the second argument when you have one.
      </Tab>
    </Tabs>
  </Step>
  <Step title="Read domains">
    `GET /api/v1/domains` returns the domains on your instance, one row per domain, with a `source` field on each row. Filter with `?source=all` (the default), `?source=levelrail` or `?source=cloudflare`. Any other value returns `400` with the code `invalid_source`.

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

        The CLI reference lists no `--source` flag for `domains list`, so use the API when you need the filter.
      </Tab>
      <Tab title="TypeScript SDK">
        ```ts
        const domains = await lr.domains.listDomains({ query: { source: "levelrail" } });
        console.log(domains);
        ```
      </Tab>
    </Tabs>

    <Note>
    The `source` tag tells you where a row comes from. Cloudflare rows appear only when your instance has a connected Cloudflare account.
    </Note>
  </Step>
  <Step title="List DNS records">
    `GET /api/v1/dns/zones/{zone}/records` lists the records in one zone, where `{zone}` is the zone name such as `example.com`. It takes the optional filters `type` and `search`, the paging fields `limit` and `cursor`, the `source` filter described above, and `provider` when you have more than one DNS provider. Each record carries `source` and `read_only`. Pass `next_cursor` back as `cursor` to read the next page.

    Find your zone names first with `levelrail-cli dns zones list`.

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
      <Tab title="TypeScript SDK">
        The DNS routes are not grouped under a namespace in the SDK yet, so call them by operation id.

        ```ts
        const records = await lr.call("handleListDNSZoneRecords", {
          path: { zone: "example.com" },
          query: { type: "A" },
        });
        console.log(records);
        ```
      </Tab>
    </Tabs>
  </Step>
  <Step title="Check health">
    Check two things. The control plane answers at `GET /healthz`, which is public and needs no token. An app's health is on `GET /api/v1/apps/{name}/status`, which needs `read`.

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
      <Tab title="TypeScript SDK">
        ```ts
        console.log(await lr.call("handleHealthz"));
        console.log(await lr.apps.appStatus({ path: { name: "web" } }));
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
- [SDKs](/sdks): the Go and Python clients, with pagination and streaming helpers.
- [Deploying apps](/deploying-apps): the same deploy flow from the dashboard and CLI, including rollback.
- [DNS zones](/dns-zones) and [Domains](/domains): the pages behind the DNS and domain recipes.
