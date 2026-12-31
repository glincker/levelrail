---
title: "Managing databases"
description: "Create, back up, restore, upgrade and delete Postgres, MySQL, MongoDB, Redis and other databases from the dashboard, CLI or API."
"og:url": "https://docs.levelrail.com/managing-databases"
---

<div className="flex flex-wrap items-center gap-2 not-prose"><span className="inline-flex h-9 w-9 items-center justify-center rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/postgresql/default.svg" alt="PostgreSQL" title="PostgreSQL" width="24" height="24" /></span><span className="inline-flex h-9 w-9 items-center justify-center rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mysql/default.svg" alt="MySQL" title="MySQL" width="24" height="24" /></span><span className="inline-flex h-9 w-9 items-center justify-center rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mariadb/default.svg" alt="MariaDB" title="MariaDB" width="24" height="24" /></span><span className="inline-flex h-9 w-9 items-center justify-center rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mongodb/default.svg" alt="MongoDB" title="MongoDB" width="24" height="24" /></span><span className="inline-flex h-9 w-9 items-center justify-center rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/redis/default.svg" alt="Redis" title="Redis" width="24" height="24" /></span></div>

Run Postgres, MySQL, Redis, MongoDB and more, attach them to apps and back them up. Create one with a single command, or use **Databases** in the dashboard:

```bash
levelrail-cli databases create --name main --engine postgres --version 16
```

Then [attach it to an app](#attach-a-database-to-an-app) and [take a backup](/database-backup-and-restore#back-up-now).

Schedule nightly backups in the same command:

```bash
levelrail-cli databases create --name shop --engine postgres --version 16 --backup-schedule "0 3 * * *"
```

With more than one backup target, name it with `--backup-target`.

## What this covers

Create a Postgres, Redis, Valkey, MySQL, MongoDB, MariaDB, Dragonfly, ClickHouse, Meilisearch, Qdrant, Typesense, Memcached, or NATS JetStream database from the dashboard, the CLI, or the API. Levelrail runs it, generates its credentials, and can back it up on a schedule. A database is managed like an app, minus the build step and domain routing. It has its own data volume that survives redeploys and its own lifecycle (stop, start, upgrade, restore).

| I want to | Go to |
| --- | --- |
| Create a database | [Create a database](#create-a-database) |
| Connect an app to it | [Attach a database to an app](#attach-a-database-to-an-app) |
| Back it up or restore it | [Backups](/database-backup-and-restore#backups) |
| Recover to an exact second | [Point-in-time restore](/database-backup-and-restore#point-in-time-restore) |
| Reach it from my laptop | [Public access](/database-settings#public-access) |
| Upgrade the version | [Change the version](/database-settings#change-the-version) |

## Create a database

<Tabs>
<Tab title="CLI">

```bash
levelrail-cli databases create --name main --engine postgres --version 16
levelrail-cli databases create --interactive
```

`--node-id` pins a node. Without it the database is placed on the least-loaded registered node, or the local node if there is only one. `--interactive` also prompts for resource limits, public access, and a backup schedule. Check the result with `levelrail-cli databases get main` or `levelrail-cli databases status main`.

</Tab>
<Tab title="API">

`POST /api/v1/databases` validates the request, stores the record with all of its settings (size preset in `resources`, backup schedule fields, node, project, `existing_volume`) and returns `201` right away, even when Docker is down. The record shows `provision_state: "pending"` until the reconciler has a running container that accepts connections; the reconciler does every Docker step. Follow it with `GET /api/v1/databases/{name}/provision` (or the `.../provision/stream` SSE feed). Check `GET /api/v1/databases/{name}/status` for conditions.

### Your settings are never lost

A database that has no container yet shows as "Not created yet" (pending) or "Failed to create" (with the reason). Backup, restore, connect and attach actions stay disabled for it, and the backup scheduler skips it. If Docker is not reachable, the Check Docker step reads "Waiting for Docker" and retries on its own (`APP_DB_DOCKER_WAIT_INTERVAL`, doubling up to `APP_RECONCILE_REQUEUE_MAX`); "Re-check Docker" retries immediately. A step that stays failed offers:

- Retry: `POST /api/v1/databases/{name}/provision/retry`.
- Edit settings: `PUT /api/v1/databases/{name}/pending-settings` (version, size, backup schedule), then Retry. Only allowed while no container exists.
- Discard: `POST /api/v1/databases/{name}/provision/discard` with `{"confirm": true}` deletes the saved record. Data volumes are untouched.

"Ready" means the engine port accepts a TCP connection on the container address (`APP_DB_READY_PROBE_INTERVAL`, `APP_DB_READY_TIMEOUT`). The API never returns the database password, so the ready panel shows host, port and a masked connection string.

</Tab>
<Tab title="Dashboard">

Use the databases list page's create dialog. It collects name, engine, version, and node. Resource limits, public access, and a backup schedule are configured afterward from the database's Overview and Resources tabs.

</Tab>
</Tabs>

Every database appears alongside your apps on its own list page, with engine, version, and status at a glance:

<img src="/assets/screenshots/databases-list-light.png" alt="Levelrail databases list showing engine, version, and running status" className="block dark:hidden" />
<img src="/assets/screenshots/databases-list.png" alt="Levelrail databases list showing engine, version, and running status" className="hidden dark:block" />

A database's Overview tab shows its connection details, resource usage, and the public access and backup cards covered below:

<img src="/assets/screenshots/database-overview-light.png" alt="Levelrail database overview page with connection info and resource usage" className="block dark:hidden" />
<img src="/assets/screenshots/database-overview.png" alt="Levelrail database overview page with connection info and resource usage" className="hidden dark:block" />

### Placement

Omit `node_id` at creation to let the control plane pick a node, or pass it to choose one. To move an existing database, use `levelrail-cli databases set-node <name> <node-id>` (or `PUT /api/v1/databases/{name}/node`), and `databases clear-node <name>` to move it back to the local node. Placement is fleet-level infrastructure, so it needs the `root` ability. A restore waits up to `APP_RESTORE_READY_TIMEOUT` (default `3m`) for the server to answer. A move between CPU architectures uses a dump and restore: logins Levelrail made itself (the query console and read copy logins) do not block it and are recreated, while databases, users and roles you made do.

### Daily backups at creation

When you have a backup target, the create dialog shows **Back up daily**, which is on by default and runs every day at 3am to that target. With no target it links to where you add one. If the database is created but the schedule cannot be turned on, turn it on from the database's **Backups** tab.

### What happens when you create a database

`levelrail-cli databases create` waits for the database to be ready and prints each step; `--no-wait` returns right after it is recorded, and the wait follows `APP_CLI_PROVISION_POLL_INTERVAL` and `APP_CLI_PROVISION_WAIT_TIMEOUT`. The dashboard shows each step too. `levelrail-cli databases status <name>` prints the latest attempt, and the API serves it at `GET /api/v1/databases/{name}/provision` (live stream at `.../provision/stream`).

1. Request accepted: the database is saved and queued.
2. Check Docker: the node must answer. If it does not, the step fails with a Re-check Docker action.
3. Download the image: shown with a percentage and layer count. Failures here usually mean the registry is unreachable or the image tag does not exist; use Retry.
4. Create storage: the data volume. A leftover volume from a deleted database of the same name offers "Remove leftover volume and retry", which asks for explicit confirmation because it deletes that data.
5. Credentials and TLS: generated credentials and certificates. A failure means no secrets master key is configured.
6. Create the container and 7. Start the database: port or name conflicts fail here; Retry re-runs reconciliation.
8. Wait for connections: the container must stay running after start.
9. Apply size and backups, then 10. Ready.

A failed step marks every later step as skipped. Retry starts a new attempt; the last few attempts are kept (`APP_DB_PROVISION_KEEP_ATTEMPTS`, default 5), and progress events are throttled by `APP_DB_PROVISION_EVENT_INTERVAL` (default 500ms).

## Supported engines

`GET /api/v1/database-engines` serves the live list, which the dashboard's creation wizard and `databases create --interactive` read.

| Engine | `--engine` | Default version | TLS |
| --- | --- | --- | --- |
| Postgres | `postgres` | `16` | on by default |
| Redis | `redis` | `7` | on by default |
| MySQL | `mysql` | `8` | on for new databases; older ones can be switched with `PUT /api/v1/databases/{name}/tls` |
| MongoDB | `mongodb` | `7` | on for new databases; older ones can be switched with `PUT /api/v1/databases/{name}/tls` |
| MariaDB | `mariadb` | `11` | on for new databases; older ones can be switched with `PUT /api/v1/databases/{name}/tls` |
| KeyDB | `keydb` | `latest` | off; switch with `PUT /api/v1/databases/{name}/tls` |
| Valkey | `valkey` | `8` | off; switch with `PUT /api/v1/databases/{name}/tls` |
| Dragonfly | `dragonfly` | `v1.27.1` | no |
| ClickHouse | `clickhouse` | `24.8` | off; switch with `PUT /api/v1/databases/{name}/tls` |
| Meilisearch | `meilisearch` | `v1.55` | off; switch with `PUT /api/v1/databases/{name}/tls` |
| Qdrant | `qdrant` | `v1.19` | off; switch with `PUT /api/v1/databases/{name}/tls` |
| Typesense | `typesense` | `30.2` | off; switch with `PUT /api/v1/databases/{name}/tls` |
| Memcached | `memcached` | `1.6` | no |
| NATS JetStream | `nats` | `2.15-alpine` | off; switch with `PUT /api/v1/databases/{name}/tls` |

Valkey is a Redis-protocol fork (`valkey/valkey` image, tags such as `7`, `8`, `9`). It runs exactly like Redis here: passwordless on the private network, RDB snapshots on `/data`, the same backup, restore and verify path, the key-value viewer, and the same `redis://` connection URL for apps.

### Postgres flavors

Three Postgres flavors run an allowlisted extension image. The engine stays `postgres`, so backups, point-in-time restore, TLS, the database viewer, data copy, and the guarded major upgrade all behave the same. The flavor is part of the version string, `<major>-<flavor>`:

| Flavor | Version | Image | Minimum Postgres |
| --- | --- | --- | --- |
| pgvector | `17-pgvector` | `pgvector/pgvector:pg17` | 13 |
| TimescaleDB | `17-timescaledb` | `timescale/timescaledb:latest-pg17` | 15 |
| PostGIS | `17-postgis` | `postgis/postgis:17-3.5` (`18-3.6` for Postgres 18) | 13 |

Create the extension inside the database after it starts, for example `CREATE EXTENSION timescaledb;` or `CREATE EXTENSION postgis;`. The dashboard picker shows each flavor as its own card, and the database detail page shows the flavor next to the version. The Postgres create form also has a **Postgres image** selector.

```bash
levelrail-cli databases create --name geo --engine postgres --version 17-postgis
```

Flavors have no pinned patch tags, so the upgrade advisor offers no patch targets for them. Switching a flavor on an existing database is refused in place; use the guarded major upgrade or restore a backup into a new database. The restore and upgrade paths for TimescaleDB and PostGIS reuse the Postgres dump and restore code and have not been exercised against live data here, so rehearse a restore with the backup drill before relying on them.

### Postgres with pgvector

The `<major>-pgvector` flavor from the table above (for example `17-pgvector`) runs the `pgvector/pgvector:pg17` image, so `CREATE EXTENSION vector` works. Only `<major>-pgvector` with Postgres 13 or newer is accepted; anything else mentioning pgvector is rejected with a `400`.

```bash
levelrail-cli databases create --name vec --engine postgres --version 17-pgvector
```

<Warning>
The plain and pgvector images are built on different Debian releases, so a database cannot be switched between them with `set-version`: a glibc collation change can silently corrupt indexes.
</Warning>

- Plain to pgvector: `databases major-upgrade <name> --version 17-pgvector` (dump and restore, works for the same major too), or restore a backup into a new database with `--version 17-pgvector`.
- pgvector back to plain: refused.

### NATS JetStream

<Warning>
Not yet live-verified. The reconciler, connection values, backup and restore paths were tested against a fake Docker client only. Run a backup and restore it on a scratch database before relying on them.
</Warning>

A message broker with JetStream (durable streams) on the `nats` image. Only pinned `-alpine` tags are accepted, such as `2.15-alpine`, and downgrades are refused. Authentication is always on: the user is the database name and the password is generated and stored encrypted like other database credentials. The server refuses to start without one. It is private by default.

Apps get `NATS_URL` (`nats://<user>:<password>@<host>:4222`, or `tls://` with TLS on), `NATS_USER`, `NATS_PASSWORD`, `NATS_HOST` and `NATS_PORT`. There is no `database` field. With TLS on the certificate is self-signed, so give clients the `tls_ca` value.

A backup is a gzip tar of the JetStream directory taken while the server runs. Messages published during the copy can be missing, so pause publishers when you need an exact copy. A restore unpacks the archive next to the live store, then restarts the server, which swaps it in. Backup drills and database branches are not available for NATS.

```bash
levelrail-cli databases create --name events --engine nats --version 2.15-alpine
```

### Search, vector and cache engines

<Warning>
Not yet live-verified. Meilisearch, Qdrant, Typesense and Memcached were built and tested without a Docker daemon: the reconciler, backup, restore and drill paths ran against a fake Docker client, and the restore boot script ran for real under `/bin/sh` against a temporary directory. Image facts (ports, paths, env names, CLI flags, bundled tools) were read from the published images' manifests and binaries, not from a running container. Run a backup and a backup drill against a scratch database before relying on them.
</Warning>

Meilisearch, Qdrant and Typesense are HTTP API engines. Each gets one generated API key, stored with the same envelope encryption as every other database credential, and the key is never placed in a command line: in-container calls read it from the container's own environment.

| Engine | Image | Port | Data volume | API key variable | Health |
| --- | --- | --- | --- | --- | --- |
| Meilisearch | `getmeili/meilisearch` | 7700 | `/meili_data` (data in `data.ms`) | `MEILI_MASTER_KEY`, with `MEILI_ENV=production` | `GET /health` |
| Qdrant | `qdrant/qdrant` | 6333 (REST), 6334 (gRPC, private network only) | `/qdrant/storage` (data in `data`) | `QDRANT__SERVICE__API_KEY` | `GET /readyz` |
| Typesense | `typesense/typesense` | 8108 | `/data` (data in `db`) | `TYPESENSE_API_KEY` | `GET /health` |
| Memcached | `memcached` | 11211 | none | none | `stats` over TCP |

Versions must be a pinned release tag; `latest` is refused. Meilisearch and Qdrant tags keep their `v` prefix (`v1.55`, `v1.19.2`), Typesense tags do not (`30.2`). In-place version changes follow each engine's own upgrade rules: Meilisearch stays within one minor line (move to a new minor by restoring a dump into a new database), Qdrant moves up one minor at a time, Typesense moves forward only, and none of them can be downgraded.

Connected apps get these variable names by default when you leave `env_var` blank (a second connection to the same field falls back to the usual `<DATABASE>_...` name):

| Engine | `url` | `password` (the API key) | `host` / `port` |
| --- | --- | --- | --- |
| Meilisearch | `MEILISEARCH_URL` (`http://<host>:7700`) | `MEILISEARCH_API_KEY` | `MEILISEARCH_HOST` / `MEILISEARCH_PORT` |
| Qdrant | `QDRANT_URL` (`http://<host>:6333`) | `QDRANT_API_KEY` | `QDRANT_HOST` / `QDRANT_PORT` |
| Typesense | `TYPESENSE_URL` (`http://<host>:8108`) | `TYPESENSE_API_KEY` | `TYPESENSE_HOST` / `TYPESENSE_PORT` |
| Memcached | `MEMCACHED_SERVERS` (`<host>:11211`) | none | `MEMCACHED_HOST` / `MEMCACHED_PORT` |

`username` and `database` are not supported for any of these engines.

**Backups.** Each search engine is backed up through its own API, then the artifact's size and SHA-256 are measured on disk and checked again while it streams to your backup target. A snapshot task that fails or does not finish within 30 minutes, or a file that comes up short or altered, fails the backup and nothing is marked complete.

- Meilisearch: `POST /dumps`, poll `GET /tasks/{uid}`, then copy the `.dump` file. A dump includes the instance's API keys.
- Qdrant: `POST /snapshots` (a full storage snapshot), copy it, then delete it from the engine.
- Typesense: `POST /operations/snapshot` into the data volume, then copy it as a tar archive.

**Restores** upload the artifact next to the data, check it is a readable archive, and restart the container. The boot script moves the current data aside and loads the snapshot (Meilisearch `--import-dump`, Qdrant `--storage-snapshot`, Typesense starts on the snapshot directory as its data directory). The restore is confirmed only when the engine is healthy on the same boot that loaded it. If it crashes, restarts or never becomes healthy, the previous data is put back and the restore is reported as failed. While a restore is pending, the volume briefly holds the snapshot, the restored data and the previous data, so leave room for three copies.

**Verification and drills.** Verify checks the download's checksum, size and format (a gzip header for Meilisearch, intact tar end-of-archive blocks for Qdrant and Typesense). A backup drill restores into a scratch container with a throwaway key and reads the index or collection counts. When the counts did not change while the backup was taken, they are recorded with the backup, and the drill fails unless the restored counts match exactly (documents per Meilisearch index, exact points per Qdrant collection, documents per Typesense collection).

**Memcached** is a plain in-memory cache. It keeps nothing on disk, so backups are not available: the dashboard shows that instead of a backup card, and the backup, schedule and restore endpoints answer `400`. Its item memory (`-m`) is three quarters of the container's memory limit (64 MB without a limit), and UDP is off. Memcached has no practical authentication here (SASL needs a server config file and binary-protocol clients that many libraries lack), so it is reachable only on the private network and public access can bind only to the host's loopback address. A restart, upgrade or move starts with an empty cache.

The database viewer has no table or key browser for these engines. Its Explorer tab says so and shows live counts from the engine instead (`GET /api/v1/databases/{name}/engine-stats`): documents per index or collection, or Memcached's items, memory, hit rate, evictions and connections.

```bash
levelrail-cli databases create --name search --engine meilisearch --version v1.55
levelrail-cli databases create --name vectors --engine qdrant --version v1.19
levelrail-cli databases create --name cache --engine memcached --version 1.6
```

### Planned engines

Message queues and document or time-series stores such as RabbitMQ, NATS, CouchDB and InfluxDB are catalog templates, not managed engines; see the [coverage table](/migration-reference-docker#datastore-coverage).

Not available yet: CockroachDB. It needs a reconciler case, a backup dump, a restore path, a verify runner and viewer support before it can be offered.

## Attach a database to an app

Attach an already-created database to an app with `PUT /api/v1/apps/{name}/database`. The reconciler injects the resolved value as an env var the next time the app's container is created. You do not need an `app.yaml` env var of the form `{ from: "<database>.<field>" }` to do this.

<Tip>
This flow attaches at most one database per app. If an app needs more than one, or you want to see cross-node reachability before connecting, use [Connecting apps to databases](/connecting-apps-to-databases), a newer mechanism with no cap.
</Tip>

| Field | Required | Default | Notes |
| --- | --- | --- | --- |
| `database_name` | yes | none | The database to attach. |
| `env_var` | no | `DATABASE_URL` | Env var the value is injected as. |
| `field` | no | `url` | The full connection string. Others: `host`, `port`, `username`, `password`, `database`. |

Fields are validated against the engine before saving: Redis, Valkey, KeyDB, Dragonfly, Meilisearch, Qdrant, Typesense, and Memcached do not support `username` or `database`, and Memcached has no `password`. NATS has no `database`. `DELETE /api/v1/apps/{name}/database` stops injecting the env var into newly created containers and does not touch containers already running.

On the dashboard, use the **Database** card on the app's Overview page. Its "Env var / field options" disclosure covers anything past the URL default.

### Move apps to a restored database

A restore into a new database that succeeded has a **Move apps here** button in the dashboard. It lists every app and variable that will move and why any app is blocked, asks you to type the new database name, then moves one app at a time and restarts it. An app that does not start is put back, and the rest are left alone. Data written to the old database since the backup is not in the new one.

The old database is kept. **Go back** returns exactly the moved variables while the window is open. Later, or from a script, use `levelrail-cli databases switch`. Keep the page open while it runs.

## Stop, start, and delete

<Tabs>
<Tab title="CLI">

```bash
levelrail-cli databases stop <name>
levelrail-cli databases start <name>
levelrail-cli databases delete <name> [--force [--restart]] [--delete-data --confirm NAME]
```

</Tab>
<Tab title="API">

```text
POST   /api/v1/databases/{name}/stop
POST   /api/v1/databases/{name}/start
DELETE /api/v1/databases/{name}[?force=true]
```

</Tab>
</Tabs>

Stop and start flip a `suspended` flag without touching the data volume. The reconciler removes or recreates the container against the same volume. On the dashboard they are one-click actions in the database page header, with no confirmation because neither is destructive.

Delete stops and removes the container and the database record, but **keeps the data volume** (`db-<name>-data`) and every backup in your storage destination, so a mistaken delete never destroys data. The CLI's `--delete-data` flag (with `--confirm NAME`) also destroys the data volumes.

Restoring a recently deleted database takes an instance wide account with access to the environment it was in.

If apps still connect to the database, delete is refused with a `409` naming them. The dashboard then offers "Delete anyway" and the CLI takes `--force`.

### Back up and stop a database nothing uses

After you move apps to another database, the old one keeps running and using memory. `levelrail-cli unused` lists running databases with no known use, and `databases retire` backs one up and stops it:

```bash
levelrail-cli unused
levelrail-cli databases retire <name> --dry-run
levelrail-cli databases retire <name>
```

`retire` shows the plan, asks you to type the name, takes a new backup, pins it, and stops the database only if the backup succeeded. It never deletes: `databases start <name>` brings the database back with its data. In a script, pass `--confirm <name> --plan ID` with the id from `--dry-run`.

In the dashboard, open **Cleanup** and use **Back up and stop** under **Unused items**. You pick the backup target and type the name. The database is stopped only after the new backup succeeded and was pinned, and **Start again** is offered afterwards. Keep the page open while it runs: leaving before the stop step leaves the database running. If the answer to the stop is lost, the dialog reads the database again and reports the result as unclear.

A database is listed only when all of this holds for the last `unused.idle_days` days (a runtime setting, default 30):

- No app links to it or names its address in env values, secrets, shared variables, commands or files. Stopped apps count as use.
- It is not part of a stack, has no public port, no scheduled SQL, watched query, login, branch, read copy or preview, and no scheduled task, pipeline or external database record names it.
- No client connection was sampled and no rows were written. One connection during one of Levelrail's own backups is ignored, as long as minute metrics are still kept (30 days by default). Older than that, any connection counts as use, so a longer `unused.idle_days` can keep databases that have scheduled backups off the list.
- Its server has no other logical database with data in it. A backup covers only the main database, so such a server is kept.

For every other database the report says why it is kept. Connections are measured only for PostgreSQL, so other engines are never listed. An app with a secret from an external provider cannot be checked, so it keeps every database off the list. You need access to every app: with less, the report says so and lists no database. A client that connects only for a moment between two samples can be missed, so read the plan before you confirm.

### Filter the list and act on many databases

The Databases page has a search box, engine toggles and a status strip (Healthy, Needs attention, Reconciling, Stopped) whose counts double as quick filters. The filters live in the URL (`?q=orders&engine=postgres,redis&status=stopped`), so a filtered list can be bookmarked or shared. On a narrow screen the engine toggles fold behind a Filters button.

Tick rows (or press Ctrl or Cmd plus A inside the list) to open the bulk bar with Start, Stop and Back up. Each action opens a review dialog first: databases that cannot take the action (already running, already stopped, external, not created yet, no backup target) are listed as skipped. Stop asks for confirmation. The dashboard then sends one audited call, `POST /api/v1/databases/bulk`, and reports every database on its own, so a permission error or a protected database fails only that row.

The same bar has **Restart** and **Move to project**. These send one request per database, one at a time. Restart skips external, not yet created and stopped databases.

```bash
levelrail-cli databases bulk start db-a db-b
levelrail-cli databases bulk backup --selector engine=postgres,project=<id> --dry-run
levelrail-cli databases bulk stop db-a db-b --confirm-count 2 --output json
```

Every database is authorized on its own at the same ability as the single-database action (`write:sensitive`), and gets its own audit row. `--dry-run` (`dry_run: true`) returns the plan, what would run and what is skipped and why, and changes nothing. A real stop needs `confirm_count` equal to the number of targets, and refuses databases in a protected environment (stop those one at a time). Results are `ok`, `skipped` (with a reason code), `denied`, `protected`, `not_found` or `error`, in a 207 response. How many databases run at once and how many one call may target are the runtime settings `databases.bulk_concurrency` and `databases.bulk_max_items`.

Each row also has a menu with Open, Back up now and Copy connection string. The copied string holds a `<password>` placeholder, never the real password.

### Keyboard on list pages

The Apps, Databases and Builds lists share one keyboard layer. `j` and `k` move between rows, `x` selects the focused row, `Enter` opens it, `/` jumps to the filter and `?` shows or hides the shortcut line. Keys are ignored while you type in a field, and row scrolling is instant when reduced motion is on. Active filters show as chips with a clear-all; a filter that hides every row says so instead of looking like an empty list.

### Reusing a name after a delete

Because the data volume survives, a new database with the same name would find the old data. The create is still accepted (`201`), but the reconciler's Create storage step stops and asks you to choose, showing the volume name and size: "Reuse the existing volume", "Remove leftover volume and retry" (needs an explicit confirm) or "Choose another name". Sending `existing_volume` in the create request stores the choice up front:

| Choice | API field | CLI | Dashboard | Effect |
| --- | --- | --- | --- | --- |
| Reuse | `"existing_volume": "reuse"` | `--existing-volume reuse` | "Reuse old data" | The new database starts on the old data. Use the same engine and a compatible version. |
| Discard | `"existing_volume": "discard"` | `--existing-volume discard` | "Discard and start empty" | The old data, certificate, and WAL archive volumes are deleted, then the database starts empty. Refused while a container still mounts one of them. |

```bash
levelrail-cli databases create --name main --engine postgres --version 16 --existing-volume discard
```

<Note>
The check covers the control plane's own node only. A volume left on a remote node is not inspected, so remove that one yourself. Restore-as-new into a name with a leftover volume is refused the same way.
</Note>

The database advisor can warn when connections are close to `max_connections`, with a link to set up connection pooling, and when an inactive replication slot is holding WAL that can fill the disk. It also warns when Postgres transaction ids or an id column (Postgres, MySQL, MariaDB) are running out, lists slow statements and unused indexes on MySQL and MariaDB when `performance_schema` is on, and lists unused indexes and collection scans on MongoDB. Run it with `levelrail-cli databases advisor <name>`. A check the login may not run is reported as not checked. MySQL hides tables the login cannot read, and MySQL 8 can cache the next id value for up to a day. In the database explorer, **Start database** starts a stopped one.

## Stuck database: who blocks whom

On Postgres, MySQL and MariaDB, the database's monitoring page has a **Live activity** card: the session that blocks the others, the blocking tree, the session list and connections per app. **Cancel** stops the running statement, **End** closes the connection and rolls its transaction back.

```bash
levelrail-cli databases sessions <name> --blocked
levelrail-cli databases unblock <name>          # shows the root blocker and the command that ends it
levelrail-cli databases sessions timeouts <name>  # old and suggested timeouts, applying restarts the database
```

- Reading sessions needs the same access as running queries. Statement text has literals masked and is cut to `databases.sessions_statement_chars` (0 hides it).
- Cancel and End need the same access as running SQL that writes.
- Replication, backup, maintenance and Levelrail's own sessions are never offered. This includes `psql` or `mysql` opened inside the database container.
- A session is matched by id and start time, so a reused id is left alone. Cancel also matches the statement you were shown (`--statement` in the CLI), so a later statement is not cancelled in its place. MySQL and MariaDB compare the text and the start second, with two seconds of tolerance.
- When lock waits cannot be read (a missing grant, a time limit, a server version or setting that does not publish them), the status is **unknown** with the cause, never "nothing is blocked".
- When every connection is taken, the answer is `connections_exhausted`: scale down or restart the app that holds them. The apps you can see that use the database are named.
- Levelrail's TCP console and a dump are recognised on MySQL and MariaDB by their client program. When `performance_schema` is off (the MariaDB default) or not readable, they look like any other client: check the user and statement before ending such a session.
- For an external database, the card names the grants the login is missing.
- MariaDB shows row lock waits only, not table metadata lock waits. The diagnosis says so.
- In a protected environment, applying parameters now is refused, timeouts included. A staged set takes effect the next time you restart or start the database.
- Under an emergency lock nothing is applied: a staged set stays staged, also across a restart or start, until the lock is lifted.
- `statement_timeout` is optional and never part of the suggested command. It cancels every longer statement, including migrations, index builds and reports.

## Text indexes after an image change

Postgres sorts text with the system library of its image. When a newer image brings another library version, indexes built before can miss rows or accept duplicates until they are rebuilt. The database's **Extensions** page has a **Text indexes** card that compares both versions, names the affected indexes and rebuilds them with one button. The attention center shows the database until that is done.

```bash
levelrail-cli databases collation check <name>
levelrail-cli databases collation fix <name> --dry-run   # versions, indexes, disk space
levelrail-cli databases collation fix <name>             # asks for the name, then rebuilds online
levelrail-cli databases collation stop <name>            # finished indexes stay, run fix again to go on
```

- Every database on the server is checked, `postgres` and `template1` included. Number, date and `C` collation indexes are not affected and are left alone.
- Indexes are rebuilt one after the other while reads and writes go on. You can close the page. Backups, restores, stops and upgrades of the database wait until the run ends.
- The new version is recorded only after every index of a database was rebuilt and read back.
- When a unique index finds duplicates, the answer names the table, the rule and how many values repeat, never the values. Nothing is changed: merge or delete the extra rows, then run the fix again. The other indexes are still rebuilt.
- Do not deploy schema changes to the database during a rebuild.
- Exclusion constraints can only be rebuilt while reads and writes of their table wait, also while the rebuild itself waits for its turn. Choose that in the dialog or with `--allow-blocking`.
- Tables split by ranges of text are checked for rows that now belong into another partition. They are listed and never moved.
- **Cannot tell** means the image or the Postgres version does not report which library built the indexes. Alpine images and Postgres 13 and 14 are examples. Rebuild once and the library is remembered.
- A rebuild needs free disk space for a second copy of the largest index: `databases.collation_disk_percent` and `databases.collation_min_free_mb`. `databases.collation_lock_wait_seconds` and `databases.collation_index_minutes` limit the wait for old transactions and the time per index.
- An index on a function that names other functions or tables without their schema cannot be rebuilt this way. The answer names the index: set a fixed `search_path` on the function, then run the fix again.
- Postgres 14.0 to 14.3 can damage an index that is rebuilt in use, so the rebuild asks for a newer patch version first.
- Read copies get the rebuilt indexes from the primary and must run the same image.
- Checking needs the access of running queries. Rebuilding and stopping need a root user, not an agent token, and are refused in a protected environment.

API: `GET /api/v1/databases/{name}/collation`, `GET .../collation/run`, `POST .../collation/rebuild` with `plan_hash` and `confirm`, `POST .../collation/stop` with `run_id`.

## Troubleshooting

<AccordionGroup>
<Accordion title="Database creation fails with 'Error: database already exists'">

Likely cause: A database with that name already exists, running or stopped.

How to confirm: `levelrail-cli databases list`, or search the Databases page.

Fix: Choose a different name, or delete the existing database first with `levelrail-cli databases delete <existing-name> --confirm <existing-name>` if you no longer need it.

</Accordion>
<Accordion title="Database creation hangs or stays in 'pending' state">

Likely cause: The reconciler has not processed the database resource yet, or Docker ran out of disk space on the node where it is being placed.

How to confirm: `levelrail-cli databases status <name>` (or the status card on the database's Overview) shows the condition and reason. If it stays "pending" for more than 2 minutes, check the control plane logs: `lrail logs --since 5m | grep database`.

Fix: Wait a minute for the next reconcile pass (every 15 seconds). If it is still pending after 3 minutes, check the node's free disk space with `levelrail-cli nodes list`, and free space with `levelrail-cli janitor run --node <id>` if it is running out. Avoid `docker system prune` there: it removes stopped containers and images you may still need.

Still stuck: Check the reconciler logs with `lrail logs database <name>` or read the full resource status: `levelrail-cli databases get <name> --output json | jq '.status'`.

</Accordion>
<Accordion title="Cannot connect to database from an app, 'Connection refused' or 'Host not found'">

Likely cause: The database and app are on different nodes, or internal DNS is not resolving the database hostname.

How to confirm: Check where the database is running: `levelrail-cli databases status <name>` shows the node. Check where the app is running: `levelrail-cli apps status <web-app>` shows "Nodes". If they differ, the network may need to be configured. Try pinging from inside the app container: `levelrail-cli apps exec web -- ping <database-name>`.

Fix: Put the app and the database on the same node (use `levelrail-cli databases set-node <name> <node-id>`), or verify that WireGuard mesh networking is enabled and working between nodes. For single-node setups, they should both run on the local node by default.

See also [Connecting apps to databases](/connecting-apps-to-databases) and [Network topology](/network-topology) for cross-node reachability.

</Accordion>
<Accordion title="Database volume failed to mount or 'permission denied' on data files">

Likely cause: The host running the database lost access to its data volume, or the volume is corrupted.

How to confirm: SSH to the node and check if the volume exists: `docker volume ls | grep <database-name>`. Check disk status: `df -h | grep levelrail` or `docker system df`.

Fix: If the volume exists but is unmounted, try restarting the database: `levelrail-cli databases stop <name> && levelrail-cli databases start <name>`. If the volume is missing or corrupted, restore from a backup: `levelrail-cli backups list <name>`, then `levelrail-cli backups restore <name> --backup <id>`.

Still stuck: See [Backup recovery](/backups-and-storage) for full recovery procedures.

</Accordion>
</AccordionGroup>

## More in this guide

<CardGroup cols={2}>
  <Card title="Backup and restore" href="/database-backup-and-restore">
    Backups, restores, point-in-time and branches.
  </Card>
  <Card title="Settings and upgrades" href="/database-settings">
    Public access, TLS, limits, parameters and upgrades.
  </Card>
  <Card title="API and CLI" href="/database-api">
    Endpoints and commands for scripting.
  </Card>
</CardGroup>

## Next steps

<CardGroup cols={2}>
<Card title="Connecting apps to databases" href="/connecting-apps-to-databases">

Connect an app to several databases and read reachability badges.

</Card>
<Card title="Backup targets and storage" href="/backups-and-storage">

Retention, volume backups, and registry credentials.

</Card>
<Card title="Database upgrades" href="/database-upgrades">

Patch and minor upgrades in a maintenance window, with backup and revert.

</Card>
<Card title="Identity and access" href="/identity-and-access">

How the `write:sensitive` and `root` abilities are granted.

</Card>
<Card title="App spec reference" href="/app-spec-reference">

Bind address rules and `{ from: "<database>.<field>" }` env vars.

</Card>
<Card title="Database viewer" href="/database-viewer">

Browse schemas and rows, or run read-only SQL.

</Card>
</CardGroup>

## Sections that moved {#sections-that-moved}

Older links to this page still work. Details now live here:

- <span id="back-up-now" /><span id="backups" /><span id="branch-a-database" /><span id="check-the-recoverable-window" /><span id="download-or-delete-a-backup" /><span id="enable-continuous-wal-archiving" /><span id="export-import-and-clone" /><span id="masked-branches-and-previews-postgres" /><span id="mysql-and-mariadb" /><span id="point-in-time-restore" /><span id="postgres-into-a-new-database" /><span id="restore-as-new-non-destructive" /><span id="restore-in-place-destructive" /><span id="restore-safety-checks" /><span id="restore-to-a-timestamp" /><span id="scheduled-backups" /><span id="take-a-physical-base-backup" /><span id="verify-a-backup" /><span id="wal-retention-and-disk-use" /><span id="why-the-database-goes-offline-during-a-restore" />[Backup and restore](/database-backup-and-restore)
- <span id="certificate-details" /><span id="change-the-version" /><span id="clickhouse" /><span id="dump" /><span id="engine-notes" /><span id="engine-parameters" /><span id="engine-parameters-engine-parameters" /><span id="keydb-and-dragonfly" /><span id="no-slow-queries-in-the-results" /><span id="postgres-major-version-upgrade" /><span id="preflight" /><span id="public-access" /><span id="resource-limits" /><span id="slow-query-log" /><span id="snapshot" /><span id="suspend" /><span id="tls" /><span id="verify" /><span id="wipe-upgrade-restore" />[Settings and upgrades](/database-settings)
- <span id="known-limits" /><span id="reference" />[API and CLI](/database-api)
