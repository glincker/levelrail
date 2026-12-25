---
title: "Database settings and version upgrades"
sidebarTitle: "Settings and upgrades"
description: "Public access, resource limits, TLS, engine parameters, version changes, Postgres major upgrades, engine notes and the slow query log."
"og:url": "https://docs.levelrail.com/database-settings"
---

Change how a database runs. Back it up before a version change.

## Public access

By default a managed database is reachable only from the platform's Docker network. Public access binds it to a host port so you can use pgAdmin, TablePlus, RedisInsight, or similar tools from your machine.

<Warning>
**Redis, Valkey, KeyDB, and Dragonfly can run without a password**

These engines run passwordless by default (Dragonfly gets a password when TLS is switched on), so publishing the port gives unauthenticated read and write access to the whole dataset. The dashboard gates the toggle behind an "I understand this database has no password" checkbox for them. Postgres, MySQL, MongoDB, MariaDB, and ClickHouse get generated passwords and a plain, non-blocking warning.
</Warning>

<Tabs>
<Tab title="CLI">

```bash
levelrail-cli databases public-access set <name> [--port N] [--bind-address ADDR]
levelrail-cli databases public-access clear <name>
```

</Tab>
<Tab title="API">

```text
PUT    /api/v1/databases/{name}/public-access
DELETE /api/v1/databases/{name}/public-access
```

</Tab>
<Tab title="Dashboard">

Use the **Public access** card on the database's Overview tab. The port field is editable only before you enable access.

</Tab>
</Tabs>

**Port selection**

- Leave `port` at `0` or omit it to auto-assign the next free port.
- A specific port must be in `1024-65535`. The reserved ports `80`, `443`, `8080`, and `9443` are rejected.
- Changing the port while access is already enabled is a state change.

**Bind address**

`bind_address` chooses which interface the port binds to: `private` (loopback only, the default when omitted), `public` (every interface, an explicit opt-in), or a literal IP address. See [Bind addresses and exposure](/app-spec-reference#bind-addresses-and-exposure) for the full rules. A database that was already public before this field existed keeps that exposure (backfilled to `public`). Re-enabling later without an explicit `bind_address` uses the `private` default.

Clearing public access reverts to internal-only, and the reconciler replaces the container without the host port binding on its next pass.

## Resource limits

Set memory, CPU, swap, and CPU pin (`cpuset`) with `PUT /api/v1/databases/{name}/resources`. Omit a field or set it to `null` to clear it.

```bash
levelrail-cli databases set-resources <name> [--memory 512Mi] [--cpu 0.5] [--swap-memory SIZE] [--cpuset-cpus RANGE]
levelrail-cli databases resource-recommendation <name>
```

When the database has a running container, new limits apply live. If the container does not exist yet or the node is unreachable, they apply on the next restart. The response's `resources_applied_live` field says which happened.

`GET /api/v1/databases/{name}/resource-recommendation` suggests memory and CPU from the database's historical usage, the same feature as for apps. On the dashboard, the **Resources** tab has a recommendation card above the limits editor.

## TLS

Postgres and Redis get TLS enabled automatically at creation, with a self-signed certificate generated once and persisted through the secrets mechanism. TLS shows as on once a certificate exists for the database.

MySQL, MariaDB and MongoDB databases created from this release on get the same certificate and the server offers TLS (MongoDB with `preferTLS`), but plaintext connections are still accepted, so existing clients keep working and a client opts in with its own TLS setting. Databases created before this release are not switched automatically: they have no stored TLS mode and keep running as they were. `PUT /api/v1/databases/{name}/tls` with `{"enabled": true}` turns it on for an existing MySQL, MariaDB, MongoDB, Redis, Valkey, KeyDB or Dragonfly database and `false` turns it off (the stored certificate is deleted); the reconciler then replaces the container, and data lives on its volume. Valkey and KeyDB are plaintext until switched on, then run the same TLS-only setup as Redis (plaintext port disabled, TLS on port 6380, `rediss://` for attached apps); backups and the health probes detect the certificate and use the TLS port. Postgres is always on and cannot be switched. ClickHouse, Meilisearch, Qdrant and Typesense are plaintext until switched on with the same endpoint. Meilisearch, Qdrant and Typesense then serve HTTPS only, on the same port, and attached apps get an `https://` URL. ClickHouse closes plaintext HTTP, serves HTTPS on 8443 and secure native on 9440 (apps get port 8443 with `secure=true`), and keeps plaintext native 9000 on the private network for backups. HTTP clients usually verify certificates, so pass them the `tls_ca` value. Dragonfly and Memcached have no TLS. The certificate is self-signed, generated once and never rotated automatically. It is built and tested with fakes and local Docker, not proven on a real host.

Dragonfly refuses TLS without a password, so switching TLS on creates a generated one (databases keep their plain, passwordless setup until then) and attached apps get `rediss://` with it on the normal port 6379. Optional TLS is not offered for Dragonfly.

Both engines have an "encrypt without verifying" mode in their standard connection URI (Postgres `sslmode=require`, Redis `rediss://`), which mainstream client libraries honor with no app-side change. When an app attaches to a TLS-enabled database, it automatically gets the TLS form of the connection string: `?sslmode=require` appended for Postgres, or `rediss://` on the TLS-only port for Redis, Valkey and KeyDB. Nothing in `app.yaml` opts into this.

<Accordion title="Certificate details">
The certificate is self-signed ECDSA P-256 and valid for ten years. It is never presented to a party that verifies its issuer, so rotation is a deliberate operator action, not forced by expiry. It is ECDSA rather than ed25519 because libpq's SCRAM channel binding fails on an ed25519 certificate, which broke `psql`, psycopg2, and other libpq clients using the default `sslmode=require` URL. Databases created by an earlier release get a new certificate and are recreated once, automatically, the next time the reconciler sees them.
</Accordion>

## Engine parameters {#engine-parameters}

Tune a running engine without a custom image: `GET /api/v1/databases/{name}/params` lists each allowed parameter with its default, the value the container runs with, and any staged value. Only a fixed allowlist per engine is accepted, each with a typed check (whole number or decimal ranges, sizes such as `256MB`, fixed options, on or off). Values are re-rendered from the parsed number or option, so quotes, spaces, `;`, `=`, backslashes and newlines are refused.

| Engine | Parameters |
| --- | --- |
| Postgres | `max_connections`, `shared_buffers`, `effective_cache_size`, `work_mem`, `maintenance_work_mem`, `max_wal_size`, `checkpoint_completion_target`, `random_page_cost`, `effective_io_concurrency`, `default_statistics_target`, `statement_timeout`, `idle_in_transaction_session_timeout`, `jit` |
| MySQL, MariaDB | `max_connections`, `innodb_buffer_pool_size`, `max_allowed_packet`, `tmp_table_size`, `max_heap_table_size`, `sort_buffer_size`, `table_open_cache`, `wait_timeout`, `interactive_timeout`, `innodb_lock_wait_timeout`, `innodb_flush_log_at_trx_commit`, `character_set_server` |
| Redis, Valkey | `maxmemory`, `maxmemory-policy`, `maxclients`, `timeout`, `tcp-keepalive`, `hz`, `appendfsync`, `lazyfree-lazy-eviction` |
| MongoDB | `wiredTigerCacheSizeGB`, `maxConns`, `slowms` |

Settings that change network exposure, TLS, authentication, file paths, archiving, plugins or included files (for example `listen_addresses`, `archive_command`, `shared_preload_libraries`, `local_infile`, `secure_file_priv`, `requirepass`, `rename-command`, `bind_ip`, Redis `appendonly`) are managed by the platform and always refused. The connection parameters are capped by the `databases.params_max_connections` runtime setting (default 5000). Memory sizes are capped at 75 percent of the database memory limit, or by `databases.params_max_memory_mb` (default 4096) when it has none. The memory cap is applied again when the container is rendered: a stored size above the current cap runs at the cap, in the same unit. A change to `databases.params_max_memory_mb` never restarts a database by itself, it applies when the database next restarts or a change is applied. The connection cap is checked only when a change is staged. `appendonly` stays refused for Redis and Valkey because in-place restores of a server that runs with an append only file are not AOF-aware yet.

A change never restarts the database by itself. `PUT .../params` with `{"set": {...}, "unset": [...]}` (or `{"rollback": true}` for the set that ran before the last apply) stages it and needs write ability on the database. `POST .../params/apply` with `{"confirm": true}` (write:sensitive) promotes it (refused in a protected environment or under an emergency lock), and the reconciler replaces the container through its usual sequential replace and recreate guard; the next `databases start` or restart applies a staged change too, unless an emergency lock is on. `DELETE .../params/pending` discards it. Every stage, apply and discard is in the audit log with the parameter names and values. The dashboard has a **Engine parameters** card on the database overview. It is built and tested with fakes, not yet proven on a real host.

If a running database is replaced with a newly applied set and the new container then never accepts connections within the readiness timeout (`APP_DB_READY_TIMEOUT`, measured from when the new container started), crash loops (`APP_DB_CRASH_LOOP_RESTARTS`), or exits with a non-zero code on two starts in a row, the reconciler restores the set that ran before, once per apply, and replaces the container again over the same data volume. The failed set is kept as the previous set, so it can be staged again with `{"rollback": true}`. Image pull, volume and replace failures never trigger it, and neither does a fresh create (for example the start of a stopped database) since there is no running baseline to return to. A replace that also changes the image (a version change) is not watched, so a failing upgrade never rolls back a good set, and databases on remote agent nodes are not watched because the control plane cannot probe their containers. The watch lives in the control plane process, so a restart during that window skips the rollback. `GET .../params` then shows `rolled_back` with `at` and `reason`, and the audit log has a `database.params.auto_rollback` entry from the system actor. If the restored set fails too it stays as is, and the next explicit apply clears the record.

A version change never applies a staged set: `PUT .../version` answers with a `Levelrail-Params-Pending: staged` header and `upgrade-now` with `params_pending: true`, and `databases upgrade-now` prints a note to run `databases params apply`. Both re-check the running set against the new version with the same validators staging uses. A parameter the new version refuses blocks the change with 409 listing it, unless `drop_incompatible_params` (`--drop-incompatible-params` in the CLI) removes it, which is audited as `database.params.drop_incompatible`. On `PUT .../version` the drop and the version change commit together; on `upgrade-now` the drop happens right after the upgrade was accepted and before its backup finishes, outside the upgrade run itself. An apply also refuses a staged set the current version would not accept.

Stuck sessions: **Live activity** on the monitoring page (and `databases sessions timeouts <name>`) offers `idle_in_transaction_session_timeout` on Postgres and `innodb_lock_wait_timeout` on MySQL and MariaDB, with the old and new value before applying and an undo. `statement_timeout` is an unchecked option on Postgres: it cancels every longer statement, including migrations, index builds and reports. The suggested values are the `databases.sessions_*` runtime settings.

## Put an idle database to sleep

Stop a database you are not using and wake it when you need it. Open the database's overview and press **Sleep now**. Waking recreates the container.

Levelrail refuses to sleep a database that is busy or still needed: linked apps are running or cannot be checked, a backup, restore, import or upgrade is in progress, the connection pooler is on, the environment is protected, another database that depends on it is busy, or it is already stopped by hand. The reason is shown with the refusal.

For nights and weekends, create a schedule under **Sleep schedules** on the Databases or Apps list. A schedule has a timezone, a sleep time and a wake time in cron form, and the apps and databases it covers.

Over the API: `GET /api/v1/databases/{name}/sleep` shows the state and any blockers, `POST .../sleep/now` and `POST .../sleep/wake` act on it, and schedules live under `/api/v1/sleep/schedules`.

## Change the version

```bash
levelrail-cli databases set-version <name> 16.4
```

`PUT /api/v1/databases/{name}/version` (dashboard: **Change** next to the version on the Overview tab) swaps the image tag. The container is stopped and recreated over the same data volume, so take a backup first.

| Engine | What is accepted |
| --- | --- |
| Postgres, MongoDB, ClickHouse | Only minor and patch changes. A major change would corrupt the data directory and is refused with a `409`. |
| MySQL, MariaDB | Only patch changes inside one release series, such as `8.4.5` to `8.4.6`. Another series is refused with a `409`. |
| Redis, Valkey, KeyDB, Dragonfly | A newer major is allowed, but never going back. |

For a Postgres, MySQL or MariaDB major upgrade, use the guarded flows below. For the other engines, back up, then restore into a new database on the new version with `backups restore-as-new`. To see which patch and minor releases are available, which fix CVEs, and to apply them automatically in a maintenance window with a backup first and an automatic revert, see [Database upgrades](/database-upgrades).

<Note>
Postgres 18 and newer images moved their default data directory outside the path this platform mounts, which would lose data on any container recreate. For version 18 and above the controller pins `PGDATA` back to the mounted path.
</Note>

### Postgres major version upgrade

<Tabs>
<Tab title="CLI">

```bash
levelrail-cli databases major-upgrade <name> --version 17 [--confirm NAME]
levelrail-cli databases major-upgrades <name>
levelrail-cli databases major-upgrade-rollback <name> <id> [--confirm NAME]
levelrail-cli databases major-upgrade-discard <name> <id>
levelrail-cli databases upgrades [<name>]
levelrail-cli databases upgrade-policy <name>|--platform [--auto off|patch|minor] [--window CRON] [--duration 2h] [--timezone TZ]
levelrail-cli databases upgrade-now <name> <version> [--confirm NAME]
```

</Tab>
<Tab title="Dashboard">

Use the **Major version upgrade** card on a Postgres database's Overview tab. Type the database name to enable the button.

</Tab>
</Tabs>

The database is offline while this runs, and the data files are never converted in place. The phases, in order:

<Steps>
<Step title="Preflight">

Checks free space in the data directory and that the target image can be pulled. A version that does not exist fails here, before any downtime.

</Step>
<Step title="Suspend">

The database stops cleanly.

</Step>
<Step title="Snapshot">

The data volume is copied to `db-<name>-data-pre<major>-<id>`.

</Step>
<Step title="Dump">

A temporary container on the old version starts on that snapshot, which proves the snapshot boots and makes the dump consistent. `pg_dump` and a per-table row count are taken from it. A dump without the pg_dump completion marker is refused.

</Step>
<Step title="Wipe, upgrade, restore">

The live volume is emptied, the version is changed, the reconciler starts the new version, and the dump is replayed in a single transaction.

</Step>
<Step title="Verify">

The server must report the target major, and every public table's row count must equal the old cluster's.

</Step>
</Steps>

A failure before the wipe unsuspends the database on the old version and removes the snapshot, so nothing changed. A failure after the wipe (a restore error, a count mismatch, the new version not starting) rolls back automatically: the snapshot is copied back, the old version is restored, and the attempt is marked `rolled_back`. If a control plane restart interrupts an upgrade, it settles the attempt the same way on the next start. If a rollback itself fails after the live volume was emptied, the attempt stays `running` with the error and the snapshot volume's name, that volume is left intact, and the database stays stopped. Fix the cause and restart the control plane to try again.

After a success the snapshot is kept so `major-upgrade-rollback` can undo the upgrade (every write since is lost) until you run `major-upgrade-discard` to free the disk. A recorded snapshot volume is protected from orphaned volume cleanup.

Limits:

- Roles other than the database's own user are not part of a single-database dump. Objects owned by another role make the restore fail, which rolls back safely, but the upgrade cannot proceed until that ownership is changed.
- Only the `public` schema's tables are counted in verification, matching what restore recreates.
- It is refused while point-in-time restore is enabled, because its base backups and WAL cannot be replayed on another major version. Disable it, upgrade, enable it again, and take a new base backup. Downgrades across a major are refused.
- It needs free disk for the snapshot (the data volume's size again) on the Docker host, plus the dump file in the data directory. A copy that runs out of disk fails before the wipe and changes nothing.
- Apps connected to the database see downtime for the whole run.
- Each wait (a container stopping, starting, accepting connections) is bounded by `APP_MAJOR_UPGRADE_WAIT`, a Go duration defaulting to 5 minutes. Raise it for a large cluster that needs longer crash recovery.
- Postgres, and MySQL and MariaDB as described next. The other engines use backup and restore-as-new.

### MySQL and MariaDB major version upgrade

The same commands and API routes upgrade MySQL and MariaDB. The dashboard card is Postgres only, so use the CLI. A major version here is a release series, such as MySQL 8.0 to 8.4 or MariaDB 10.11 to 11.4.

```bash
levelrail-cli databases major-upgrade <name> --version 8.4 --check
levelrail-cli databases major-upgrade <name> --version 8.4 --wait --timeout 1h
levelrail-cli databases major-upgrade-rollback <name> <id>
```

The database is offline while it runs. The steps differ from Postgres in one way: the dump is loaded into a private container on the new version and checked there, and the database only comes back after that check passed.

1. **Preflight** reads the running server and refuses before any downtime if something would be lost.
2. **Suspend and snapshot** stop the database and copy its data volume.
3. **Dump** starts the old version on the snapshot with the event scheduler off and dumps the managed schema with views, triggers, routines and events.
4. **Restore and verify** load the dump on the new version, then compare row counts per table, character sets, column names and types, indexes, constraints, views, triggers, routines and events with the old server.
5. **Handover** starts the database on the new version.

The database cannot be started, woken, restored in place or deleted while an upgrade or rollback runs (starting a project lists it under failed databases), and neither can begin while a patch or minor upgrade or a restore of it is running. A failure between emptying the live volume and the handover puts the snapshot and the old version back. From the handover on, apps may already write, so nothing is rolled back automatically: the attempt is marked `failed` and you decide. The snapshot is kept after a success until you run `major-upgrade-discard`.

It is refused when:

- There is no successful backup, or the newest is older than the `databases.major_upgrade_restore_point_max_age_hours` setting.
- The target is an older series, the same series, or a prerelease.
- MySQL would skip 8.4 on the way to 9, or runs a version before 8.0.
- The server holds something the dump leaves behind: other logins or schemas, extra or reduced privileges of the owner login, `SET PERSIST` settings, plugins, loadable functions, or system versioned tables.
- The MySQL owner login uses a sign-in plugin other than `caching_sha2_password`.
- A table has a `FLOAT` column. The dump prints `FLOAT` with six digits, so values would change. `DOUBLE` holds every `FLOAT` value exactly, so change the column type first.
- Point-in-time restore is enabled.
- The database runs on another node.

A rollback is refused, with nothing changed, if the snapshot does not accept the current password. That happens when the password was rotated after the upgrade. `major-upgrades` shows the reason in the ERROR column.

## Engine notes

<AccordionGroup>
<Accordion title="ClickHouse">

Backups are DDL plus rows as SQL. The image's entrypoint puts `CLICKHOUSE_DB` and `CLICKHOUSE_USER` into unquoted SQL, so the controller passes a sanitized form of the name (hyphens and dots become underscores). A database named `web-db` therefore uses `web_db` inside ClickHouse. The dump strips the source database's name from each table's DDL so restore-as-new works into a database with a different name. Backups taken before that fix restore only into a database with the same ClickHouse identifier.

</Accordion>
<Accordion title="KeyDB and Dragonfly">

Backups are RDB snapshots. KeyDB images ship `keydb-cli` instead of `redis-cli`, so the upgrade health check and the connection probe use whichever client the image has and report a failure if it has neither. This was checked against the repo's local Docker KeyDB test, not on a real host. The Dragonfly image ships no client, so its health check and connection probe send PING, INFO and CONFIG GET over a bash `/dev/tcp` socket on port 6379 inside the container, and report a failure if the image has no bash. Only the script text and its parsing are tested; it has not been run against the real Dragonfly image. Dragonfly starts one io thread per CPU and refuses to start when the threads times 256MiB exceed the available memory, which a many-core host with little RAM can hit and loop on forever. Set `APP_DRAGONFLY_PROACTOR_THREADS` (for example `2`) on the control plane to cap it for Dragonfly databases created or recreated afterward. An existing container keeps the command it was created with: remove it so the reconciler recreates it (the data volume is kept).

</Accordion>
</AccordionGroup>

## Slow query log

Slow query logs capture individual statements over a duration threshold, so you can find expensive queries before they cause an incident. They are available for Postgres and MySQL only. Redis has no log-based slow query record, and other engines return an error. For browsing schemas and rows or running ad hoc read-only SQL, see [Database viewer](/database-viewer).

Postgres reads slow statements from the container's own log stream. MySQL reads the slow log file from the running container (`/var/log/mysql/slow.log`) and is configured with `slow_query_log=ON` at creation. The threshold is 1000 ms by default. Set `APP_DATABASE_SLOW_QUERY_THRESHOLD_MS` on the control plane to change it. Results are sorted by duration, longest first, 100 per page by default (maximum 500).

<Tabs>
<Tab title="CLI">

```bash
levelrail-cli databases slow-queries <name> [--since DURATION] [--from RFC3339] [--to RFC3339] [--limit N] [--offset N]
```

- `--since DURATION`: how far back to search (default `1h`).
- `--from` and `--to`: an RFC3339 window. `--from` overrides `--since`, and `--to` defaults to now.
- `--limit N` and `--offset N`: pagination (default limit 100, maximum 500).

```text
$ levelrail-cli databases slow-queries main --since 1h
Query                                              Duration (ms)  Rows Examined
SELECT * FROM large_table WHERE ...               2345.67        1500000
SELECT COUNT(*) FROM users WHERE ...              1523.21        2000000
```

</Tab>
<Tab title="Dashboard">

The database Overview page has a **Slow Queries** tab with a time-range picker (default last hour) and a table sorted by duration. Rows examined is shown for MySQL only.

</Tab>
<Tab title="API">

`GET /api/v1/databases/{name}/slow-queries` takes `from`, `to` (RFC3339), `limit`, and `offset`, and returns:

```json
{
  "entries": [
    {
      "timestamp": "2026-09-22T14:32:07Z",
      "duration_ms": 2345.67,
      "query": "SELECT * FROM users WHERE...",
      "rows_examined": 1500000
    }
  ],
  "total": 342
}
```

</Tab>
</Tabs>

<Accordion title="No slow queries in the results?">
- Postgres: the statement must have exceeded the threshold. Faster queries never appear, however wide the window.
- MySQL: the slow log file exists only after at least one slow statement has run. A new or never-slow database returns an empty result.
- Either engine: if the container is stopped or crashed, nothing new is logged.
</Accordion>

## Next steps

<CardGroup cols={2}>
  <Card title="Managing databases" href="/managing-databases">
    Create, attach and delete databases.
  </Card>
  <Card title="Backup and restore" href="/database-backup-and-restore">
    Backups, restores, point-in-time and branches.
  </Card>
  <Card title="API and CLI" href="/database-api">
    Endpoints and commands for scripting.
  </Card>
</CardGroup>
