# Levelrail TypeScript SDK

TypeScript SDK for Levelrail, an open source self-hosted PaaS: a typed API client to deploy and manage apps on your own servers. Levelrail is a Vercel, Heroku and Coolify alternative with git push deploys, preview environments, rollbacks, free HTTPS and managed databases.

[Docs](https://docs.levelrail.com) &middot; [GitHub](https://github.com/glincker/levelrail) &middot; [Live demo](https://demo.levelrail.com) &middot; [API reference](https://docs.levelrail.com/api-reference)

Typed client for the Levelrail control plane API. No runtime dependencies, uses the built-in `fetch` (Node 20 or newer, Deno, Bun, browsers). The operation list and the namespaced methods are generated from `docs/public/openapi.json` by `scripts/gen-ts-sdk.mjs`. Request and response bodies are typed where the OpenAPI file describes them, and are `unknown` elsewhere.

The package name `levelrail-sdk-placeholder` is a placeholder until the npm scope is chosen. The package is marked private and is not published.

## Quickstart

Build it from a checkout:

```sh
git clone https://github.com/glincker/levelrail
cd levelrail/sdk/typescript
npm install && npm run build
```

## Setup

```ts
import { Levelrail } from "levelrail-sdk-placeholder";

const lr = new Levelrail({
  baseUrl: "https://control-plane.example.com", // or LEVELRAIL_API_URL
  token: process.env.LEVELRAIL_TOKEN,           // or set LEVELRAIL_TOKEN
});
```

Namespaces: `apps`, `deploys`, `staticSites`, `nodes`, `builders`, `environments`, `tokens`, `domains`. Every other operation is reachable with `lr.call("<operationId>", { path, query, body })`. Path parameters are required and typed from the route.

## Examples

### 1. Deploy an image

```ts
const idem = crypto.randomUUID();
await lr.apps.createApp({ body: { name: "web", image: "nginx:1.27", port: 80 } }, { idempotencyKey: idem });
const deploy = await lr.deploys.triggerDeploy({ path: { name: "web" }, body: {} }, { idempotencyKey: crypto.randomUUID() });
console.log(deploy);
```

### 2. Upload a Pages site

The control plane fetches an https `.zip` or `.tar.gz` and publishes it as the first deploy.

```ts
await lr.staticSites.createStaticSite({
  body: { name: "docs", domains: ["docs.example.com"], source_url: "https://files.example.com/site.zip" },
});
const deploys = await lr.staticSites.listStaticSiteDeploys({ path: { name: "docs" } });
```

### 3. List builders

```ts
const envs = await lr.environments.listAllEnvironments();
const builders = await lr.builders.getEnvironmentBuilders({ path: { id: "env_123" } });
```

### 4. Stream deploy status

```ts
const ctl = new AbortController();
for await (const ev of lr.deploys.deployLogStream({ path: { name: "web", deployId: "dep_123" } }, { signal: ctl.signal })) {
  console.log(ev.event, ev.data); // call ctl.abort() to stop early
}
```

### 5. Create a token

Token creation is session-only on the server, so run this with a session-authenticated deployment of the client. Listing works with a root token.

```ts
const created = await lr.tokens.createToken({ body: { name: "ci", abilities: ["read", "deploy"], expires_in_days: 30 } });
const all = await lr.tokens.listTokens();
```

## Wait for a deploy and follow its log

```ts
for await (const entry of lr.followDeployLog("web")) process.stdout.write(`${entry.line}\n`);
await lr.waitForDeploy("web", "latest", { timeoutMs: 600_000 });
```

`waitForDeploy` throws `DeployError` (with `reason` and `code`) when the deploy ends any other way than healthy, and `DeployTimeoutError` when time runs out. Pass a concrete deploy id when you have one. Known event type names are exported as `EventType`.

## Errors, retries, aborts

- Non-2xx responses throw `LevelrailApiError` with `status`, `code`, `message`, `requestId` and `fix` from the API error body. Connection failures throw `LevelrailNetworkError`.
- `429` is always retried. `500`, `502`, `503` and `504` are retried for GET, PUT and DELETE, or for any request that carries an `idempotencyKey`. Backoff is exponential with jitter and honors `Retry-After`.
- Pass `signal` in the request options to abort, including during a retry wait or a stream.
- Tunables: `LEVELRAIL_SDK_MAX_RETRIES`, `LEVELRAIL_SDK_RETRY_BASE_MS`, `LEVELRAIL_SDK_RETRY_MAX_MS`, `LEVELRAIL_SDK_TIMEOUT_MS`, `LEVELRAIL_SDK_PAGE_SIZE`, or the matching client options.

Match on the typed codes instead of raw strings:

```ts
import { ErrorCode, isErrorCode } from "levelrail-sdk-placeholder";

try {
  await lr.deploys.getDeploy({ path: { name: "web", deployId: "d1" } });
} catch (err) {
  if (isErrorCode(err, ErrorCode.step_up_required)) {
    // ask the user for a fresh step-up proof, then retry
  } else if (isErrorCode(err, ErrorCode.not_found)) {
    // the deploy or app does not exist
  } else if (isErrorCode(err, ErrorCode.rate_limited)) {
    await new Promise((r) => setTimeout(r, err.retryAfterMs ?? 1000));
  } else {
    throw err;
  }
}
```

## Pagination

```ts
for await (const app of lr.paginate("handleListApps", undefined, { pageSize: 50 })) console.log(app);
const everything = await lr.listAll("handleListApps");
```

## Runnable examples

Scripts in [`examples/`](examples) read `LEVELRAIL_URL` and `LEVELRAIL_TOKEN` from the environment: `list_apps.ts`, `all_apps.ts` (pagination), `handle_errors.ts` (typed error codes) and `stream_changes.ts` (SSE). Run one from this folder with `node --experimental-strip-types examples/list_apps.ts` (Node 22.6 or newer).

## Regenerating

```sh
node scripts/gen-ts-sdk.mjs          # rewrite generated files
node scripts/gen-ts-sdk.mjs --check  # fail when they are stale
```
