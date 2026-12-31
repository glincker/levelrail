---
title: "Connecting apps to databases"
description: "Connect one app to several databases with connections, see reachability badges, and learn how connections differ from the older single database attachment."
"og:url": "https://docs.levelrail.com/connecting-apps-to-databases"
---

An app can attach to exactly one database with the older `PUT /api/v1/apps/{name}/database` flow (see [Managing databases](/managing-databases#attach-a-database-to-an-app)). Connections are the newer, more general mechanism: an app can connect to as many databases as it needs, each one landing in its own env var.

Both mechanisms coexist and write to different fields on the same app record, so an app can have one legacy attachment and several connections at the same time. Use connections for new work, since they are not capped at one database.

## Connect a database

<Tabs>
<Tab title="CLI">

```bash
levelrail-cli apps connect your-app main-db
levelrail-cli apps connect your-app cache --field host --env-var CACHE_HOST
```

</Tab>
<Tab title="Dashboard">

Open the app's detail page, find the **Connections** card, and choose **Connect a database**.

</Tab>
</Tabs>

`field` defaults to `url` (the full connection string). The other resolvable fields are `host`, `port`, `username`, `password`, and `database`. They are validated per engine the same way the older attachment flow validates them: Redis, Valkey, KeyDB, and Dragonfly do not support `username` or `database`. `password` works for Redis, Valkey, and KeyDB (it resolves to an empty value while the database has no password set) and is refused for Dragonfly. `tls_ca` is available for Postgres, Redis, Valkey, and KeyDB, `tls_port` for Redis, Valkey, and KeyDB, and `direct_url` only for Postgres.

`env_var` defaults to `<DATABASE>_DATABASE_URL` for the `url` field, or `<DATABASE>_DB_<FIELD>` otherwise (for example `MAIN_DB_HOST`). A numeric suffix is appended if that name is already taken by another env var, secret, vault ref, connection, or the legacy attachment. Pass `--env-var` to pick your own name. Connecting again with the same `env_var` replaces that entry.

To see which databases an app could connect to, run `levelrail-cli apps connections suggest your-app`. It lists every database the app could connect to (scoped to the app's project when it has one) and flags the ones already connected. It does not check engine or schema fit. `levelrail-cli apps connections list your-app` shows the current connections.

## Connect from the database side

Open a database's **Overview** page and click **Connect an app** in the **Connected apps** area. Pick the app (the only app is already selected), optionally name the variable (leave it empty for the default described above), and click **Connect**. For a SQL database, if the app has no `DATABASE_URL`, the dialog offers to use that name. The app gets the value when it restarts or deploys, and the dashboard offers a restart if your account can deploy. The same area lists every app that resolves an env var from this database. The CLI equivalents:

```bash
levelrail-cli databases link main-db your-app --apply
levelrail-cli databases links main-db
```

The connection string is resolved from the encrypted store each time the app's container is created and is never logged. After a credential rotation, restart the app to pick up the new value.

## Reachability badges

Every connection shows one of three badges, in `apps connections list` and on the dashboard's Connections card.

| Badge | Meaning |
| --- | --- |
| **Same node** | The app and the database run on the same node. The name resolves to a plain Docker container name. |
| **Cross-node (mesh DNS)** | They run on different nodes and this control plane has WireGuard mesh networking configured. The name resolves to a mesh DNS name that reaches the database wherever it runs. |
| **Cross-node, mesh disabled** | They run on different nodes but mesh networking is not configured. This connection will not reach the database. Enable mesh networking, or move the app or the database onto the same node. |

The badge compares the app's and the database's node IDs and checks whether mesh networking is configured at all. It updates whenever either resource moves.

## System-managed env vars

The dashboard labels every connection's env var **System-managed**. The reconciler injects it at container start. It is not read from your `app.yaml` `env:` block, so editing the same key in the Env tab is overwritten at the next deploy. If you need the value elsewhere (for example in a build), read it from the connection instead of duplicating it as a plain env var.

## Connection budget

Each replica of each app opens its own connection pool, so a scale up can pass the database's `max_connections`. Levelrail adds up replicas times pool size for every app linked to the same PostgreSQL, MySQL or MariaDB database. `levelrail-cli apps scale your-app --replicas 10` prints a note when the total is too high or cannot be known. It never blocks the scale.

The pool size is read from the app's plain env vars `DATABASE_POOL_SIZE`, `DB_POOL_SIZE`, `DATABASE_POOL`, `DB_POOL` or `PGPOOL_SIZE`. Secrets are not read, and without one of these the pool size is reported as unknown. The limit is the value set in the database's parameters, else the engine default. With the [connection pooler](/postgres-pooler) on, the total is compared with its `max_client_conn` instead. Connections from outside Levelrail are not counted.

The same numbers are at `GET /api/v1/apps/{name}/connection-budget?replicas=10`.

## Disconnect

```bash
levelrail-cli apps disconnect your-app CACHE_HOST
```

Disconnecting is idempotent: removing an env var that is not connected is not an error. Like the legacy attachment's detach, it stops injecting the value into newly created containers and does not touch containers that are already running.

## Next steps

<CardGroup cols={2}>
<Card title="Managing databases" href="/managing-databases">

Create, back up, and restore the databases you connect to.

</Card>
<Card title="Network topology" href="/network-topology">

See every app-to-database connection drawn across the mesh.

</Card>
<Card title="API reference" href="/api-reference">

Request and response shapes for `/apps/{name}/connections` and `/apps/{name}/connectable-databases`.

</Card>
<Card title="CLI reference" href="/cli-reference">

Every `apps connect`, `apps disconnect`, and `apps connections` flag.

</Card>
</CardGroup>
