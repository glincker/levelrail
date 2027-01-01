# Install ping collector

A Cloudflare Worker and one D1 table that receives the ping described in
[docs/install-ping.md](../../docs/install-ping.md). It keeps one row per
instance id and never stores or logs the source address. It is not deployed.

```sh
npx wrangler d1 create levelrail-telemetry   # put the id in wrangler.toml
npx wrangler d1 execute levelrail-telemetry --remote --file schema.sql
npx wrangler deploy
node --test worker.test.mjs
```

## Limits

Set in `[vars]` in `wrangler.toml`.

| Variable | Default | Effect |
| --- | --- | --- |
| `MAX_BODY_BYTES` | 512 | Larger requests get 413. |
| `RATE_PER_MINUTE` | 10 | Requests per source address, then 429. |
| `MAX_NEW_IDS_PER_DAY` | 500 | New instance ids per UTC day, then 429. Known ids still update. |

The per-source limit counts in memory in each Worker isolate, so it slows one
sender but is not a global guarantee. Add a Cloudflare rate limiting rule on
the route for that. The daily cap holds across isolates and bounds database
growth. A flood can use up the day's cap, so real new installs then wait for
their next heartbeat, and counts can still be inflated up to the cap.

## Report

Active control planes (seen in 7 days, not uninstalled), in total and by version:

```sh
npx wrangler d1 execute levelrail-telemetry --remote --file report.sql
```
