---
title: "Database viewer"
description: Browse schemas and table data, run read-only SQL, and inspect Redis keys for a managed database from the dashboard or the CLI.
"og:url": "https://docs.levelrail.com/database-viewer"
---

Look inside a managed database without opening a port or handing out its
password. The dashboard's Explorer and SQL Console tabs, the CLI, and the API
all go through the control plane, which runs the engine's own client inside
the database container. Credentials never reach the browser and are never
logged.

Supported engines: Postgres, MySQL, and MariaDB (schema, table data, SQL),
ClickHouse (schema, table data, read-only SQL), and Redis, KeyDB, and
Dragonfly (read-only key browser). MongoDB is not supported yet.

## Explorer

Open a database and choose **Explorer**.

- Schemas, tables, and views with a row estimate and total size.
- Columns with type, nullability, default, and primary key; indexes with
  their definitions.
- A paginated data grid (100 rows per page) with column sorting and a
  column filter (contains, equals, is null, is not null). Long values are
  truncated in the grid and open in full when clicked.

For Redis-compatible engines the Explorer is a key browser: pattern scan with
`SCAN`, then each key's type, TTL, and value. It cannot write.

## Redis and Valkey memory report

```bash
levelrail-cli databases redis-usage cache
```

The report shows memory by key prefix (the text before the first `:`), the biggest keys, the keys that never expire and the eviction policy with a suggested change. It reads key names, types, TTLs and `MEMORY USAGE` sizes, never values.

It is a sample. The scan stops at `database_viewer.usage_max_keys` keys (5000) or `database_viewer.usage_timeout_seconds` (15), and the report says how many keys it read out of how many. Only database 0 is scanned. `database_viewer.usage_top` sets the list length. All three are [runtime settings](/runtime-settings-observability#database_viewer).

On Redis and Valkey you apply a suggested policy through [engine parameters](/database-settings#engine-parameters), which restarts the database:

```bash
levelrail-cli databases params set cache maxmemory-policy=allkeys-lru
levelrail-cli databases params apply cache --yes
```

Read the reason before you apply it: an `allkeys-*` policy can delete any key. KeyDB and Dragonfly get the report where the image has `redis-cli` or `keydb-cli`, but Levelrail cannot change their policy. The Dragonfly image ships no client, so the report fails there. It is tested with fakes only, not against a real server.

## SQL console

Open **SQL Console**. Statements run read-only by default:

- One statement per request. Multiple statements, backslash commands, and
  `COPY` are rejected.
- The statement runs in a read-only transaction, with a statement timeout, a
  row limit, and a result size cap.
- `INSERT`, `UPDATE`, `DELETE`, DDL, `SELECT INTO`, data-modifying CTEs, and
  functions that read server files or signal other sessions are rejected.
- **Explain** and **Explain analyze** show the query plan.
- History is kept per user and database. Statements can be saved by name.

### Allowing writes

An administrator (the `root` ability) can switch the console to write mode:
turn on **Allow writes**, then type the database name to confirm. Each
statement then runs in its own committed transaction and is recorded in the
audit log with its fingerprint (never its text or results). Write mode is off
again whenever the page is reloaded.

### Edit table rows

With writes allowed, an administrator can change a table in the **Explorer**
without writing SQL. Edit cells, add rows or delete rows. The changes wait in a
list until you choose **Review**, which shows the exact SQL, and **Apply**.

- All changes run in one transaction. If a row no longer holds the values you
  saw, nothing is applied.
- **Undo** is offered until you leave the page. It restores the edited rows
  only, not what triggers or cascading deletes changed elsewhere.
- PostgreSQL, MySQL and MariaDB tables with a primary key are supported. MySQL
  and MariaDB tables also need a storage engine with transactions, such as InnoDB.
- The audit log keeps the table and the number of rows, never a value.
- `APP_DB_ROW_EDIT_MAX_CHANGES` caps the changes in one apply (default 100).

### Import a CSV file

With writes allowed, choose **Import CSV** above a table in the **Explorer**.
Pick a file, check which file column fills which table column, and import. Columns
with the same name are matched for you.

```bash
levelrail-cli databases import-csv main public.users --in users.csv --dry-run
levelrail-cli databases import-csv main public.users --in users.csv --map mail=email
```

- PostgreSQL, MySQL and MariaDB tables are supported. All rows go in as one
  transaction: if the database refuses one row, none is stored.
- An empty cell becomes NULL unless you keep empty cells as text. A table column
  no file column fills takes its default.
- Rows are only added. To change existing rows, edit them or use the SQL console.
- If the file fills an auto-numbered PostgreSQL column, move its sequence forward
  afterwards, or a later insert can reuse one of those numbers.
- For MySQL and MariaDB on the command line, name the table as `database.table`.
- The file must be UTF-8. `APP_DB_CSV_IMPORT_MAX_BYTES` (default 5 MiB) and
  `APP_DB_CSV_IMPORT_MAX_ROWS` (default 10000) cap one import.
- The audit log keeps the table and the number of rows, never a value.

### Compare two schemas

Use **Compare schemas** on the Databases page to see how two PostgreSQL
databases differ, for example production and staging. Managed and connected
databases both work. The promote dialog shows the same button when both apps
use a PostgreSQL database.

Pick the database to change and the one it should match. You get the added,
removed and changed schemas, tables, columns, indexes, constraints, views,
sequences and enum types, and SQL that makes the first match the second. Levelrail never runs
this SQL. Changes that delete or may shorten stored data are marked, in the
list and in the SQL.

You need read access to both databases. Functions, triggers, extensions, grants
and partition definitions are not compared, and a renamed column shows as one
removed and one added, so review the SQL before you run it.

### ClickHouse

The ClickHouse console is read-only for everyone, with no write mode. It
accepts one `SELECT`, `SHOW`, `DESCRIBE`, or `EXPLAIN` statement with row,
time, size, and memory limits. Comments, `SETTINGS`, `FORMAT`, the `system`
database, and functions that reach files or other servers are rejected.

## Export the schema

Schema export is beta and has not been tested on a live server.

The schema browser can export tables, columns and foreign keys as markdown or as a mermaid diagram. It holds no rows, column defaults or index definitions. It needs `read:sensitive`. From the CLI:

```bash
levelrail-cli databases schema-export main --format mermaid --file schema.mmd
```

## CLI

```bash
levelrail-cli databases schema main --columns
levelrail-cli databases query main --sql "select id, email from users order by id desc limit 20"
levelrail-cli databases query main --file report.sql --json
levelrail-cli databases query main --sql "select * from orders where total > 100" --explain
levelrail-cli databases query main --sql "update users set plan = 'free' where id = 7" --write --confirm main
levelrail-cli databases engine-stats search-main
levelrail-cli databases advisor main --severity warn
levelrail-cli databases advisor main --sql    # print only the suggested SQL, nothing is run
levelrail-cli databases advisor main --refresh    # skip the cached result and check again
levelrail-cli databases diff production staging
levelrail-cli databases diff production staging --sql > migration.sql
levelrail-cli databases diff production staging --exit-code
levelrail-cli databases query-history list main --limit 20
levelrail-cli databases query-history clear main --yes
levelrail-cli databases saved-queries add main --name recent-orders --sql-file orders.sql
levelrail-cli databases saved-queries list main
levelrail-cli databases saved-queries delete main <id> --yes
```

`databases diff --exit-code` exits with 9 when the schemas differ or could not be
read in full, so a pipeline can stop before a promotion.

History and saved queries are yours alone. Tables show each statement as one
truncated line (`--width`, default 80); `--json` prints them in full. `clear`
and `delete` send nothing without `--yes`. A saved statement may be at most
64 KiB. `engine-stats` works for search engines and Memcached only. `advisor` is Postgres only and needs query access, because its findings can include statement text from other sessions. Results are cached for a short time: use `--refresh`, or `?refresh=1` on `GET /api/v1/databases/{name}/advisor`, right after a schema change.

The slow statements check reads `pg_stat_statements` with a login that is not a superuser, and Postgres hides the text of statements other logins ran. For an external database, run `GRANT pg_read_all_stats TO <registered login>;` to show them. On a managed database the read-only role gets no extra grants, so the advisor reports how many are hidden, and you read them with the database's own login.

`db` works as a short alias for `databases`.

## Statements that got slower after a deploy

For an app that uses a managed PostgreSQL database with `pg_stat_statements` enabled, the control plane records the statement counters when a deploy starts and compares them later:

```bash
levelrail-cli apps deploys queries my-app
levelrail-cli apps deploys queries my-app <deploy-id> --fail-on-regression
```

It lists statements that are new or slower since that deploy, worst first, with literals replaced. The counters are read with the database's own login in a read-only session. You need sensitive read on the app and, for each database, sensitive read and permission to query it. `unknown` with a reason means nothing could be compared, never that all is well. The same data is at `GET /api/v1/apps/{name}/deploys/{deployId}/queries`, and the thresholds are the `databases.deploy_queries_*` settings.

## Scheduled SQL

Run one statement on a cron schedule, for example to delete old sessions or to
count the orders of the day. It needs no extra container and no extension.

```bash
levelrail-cli databases sql-schedules add main --name orders-today --cron "0 18 * * *" --timezone Europe/Berlin \
  --sql "select count(*) from orders where created_at > current_date"
levelrail-cli databases sql-schedules add main --name old-sessions --cron "0 3 * * *" \
  --sql "delete from sessions where expires_at < now()" --write --confirm main
levelrail-cli databases sql-schedules list main
levelrail-cli databases sql-schedules list --all
levelrail-cli databases sql-schedules edit main <id> --cron "30 4 * * *" --timezone Europe/Berlin
levelrail-cli databases sql-schedules run main <id> --confirm main --wait
levelrail-cli databases sql-schedules runs main <id> --rows
levelrail-cli databases sql-schedules pause main <id>
levelrail-cli databases sql-schedules resume main <id>
levelrail-cli databases sql-schedules delete main <id> --yes
```

In the dashboard, open the SQL console of the database. **Run on a schedule**
takes the statement in the editor, and the **Scheduled** list below the result
shows the last result and why it did not succeed, the next run and why a schedule paused. From there you
can open the kept runs with their first rows, run a schedule now, pause, resume,
edit or delete it. The Schedules page shows the coming runs next to backups and
jobs. The calendar feed leaves scheduled SQL out.

- The statement runs as the person or token that created it, and that access is
  checked again before every run. When it is gone, the schedule pauses and says
  why. Agent tokens and session links cannot create, change, run or resume a schedule.
- Only the person who created a schedule and administrators see it.
- You can change the name, the cron expression and the timezone. The statement
  is fixed: add a new schedule to run other SQL. New times count from the moment
  you save them, so an edit never starts a run that was already due.
- Run now does not move the next planned run. A statement that changes data asks
  for the database name again. With `--wait` the command exits with 5 when the
  run did not succeed.
- A statement that changes data needs `root` and the database name, like write
  mode. The same statement rules as in the console apply. `REFRESH MATERIALIZED
  VIEW` is not accepted by the console, so it cannot be scheduled either.
- Each run keeps its status, row count and first rows. A plain `DELETE` or
  `UPDATE` returns no rows, so its count is empty; add `RETURNING` on PostgreSQL
  to see one.
- A failed run says what kind of failure it was, never the database's own
  message. Run the statement in the console to see that.
- `unknown` means the database did not confirm a change, and `interrupted` means
  the control plane stopped during the run. After either one, a schedule that
  changes data pauses. Check the data, then resume it. It cannot be run by hand
  before that.
- If you get no answer after you start a run, the statement may have started.
  Look at its runs before you start it again. Levelrail never sends it twice.
- A schedule that paused itself, or failed 3 times in a row, shows up under what
  needs attention, without its SQL. Change the number with the runtime setting
  `database_viewer.schedule_attention_failures`. A schedule you paused yourself
  does not show up there.
- While a run is going, the next one is skipped. A run is also skipped while
  the database sleeps, and the database is not woken. A change is skipped while
  a stack with the `lock` drift policy manages the database.
- After a restart, a run that is up to 10 minutes late still starts once. An
  older one is recorded as missed.
- PostgreSQL and MariaDB can schedule reads and changes. MySQL and ClickHouse
  can schedule reads only: MySQL has no time limit for a change, so one could
  still be running when the next is due.

The limits are runtime settings named `database_viewer.schedule_*`.

## Permissions

| Action | Ability |
| --- | --- |
| Schema, table data, key browser, read-only SQL, explain, history, saved queries | `read:sensitive` |
| Write mode | `root` |

A plain `read` token cannot see row data. IAM policies scoped to one database
apply as they do for the rest of the database routes.

## Limits

Defaults are tunable through environment variables on the control plane.

| Variable | Default | Meaning |
| --- | --- | --- |
| `APP_DB_QUERY_TIMEOUT` | `15s` | Statement timeout. |
| `APP_DB_QUERY_MAX_ROWS` | `1000` | Rows returned per statement. |
| `APP_DB_QUERY_MAX_BYTES` | `4194304` | Result size cap in bytes. |
| `APP_DB_QUERY_MAX_CELL_BYTES` | `65536` | A single cell is cut at this size. |
| `APP_DB_QUERY_MAX_SQL_BYTES` | `65536` | Largest accepted statement. |
| `APP_DB_SCHEMA_MAX_ROWS` | `5000` | Tables listed by the schema browser. |
| `APP_DB_QUERY_HISTORY_KEEP` | `200` | History rows kept per user and database. |

## API

| Route | Purpose |
| --- | --- |
| `GET /api/v1/databases/{name}/schema` | Schemas, tables, columns, indexes. |
| `GET /api/v1/databases/{name}/schema/export?format=` | Tables, columns and foreign keys as `markdown` or `mermaid`. |
| `GET /api/v1/databases/{name}/schema-compare?with={other}` | Differences between two PostgreSQL databases and the SQL that makes `{name}` match `{other}`. Needs read access to both. |
| `GET /api/v1/databases/{name}/tables/{schema}/{table}/rows` | One page of rows (`limit`, `offset`, `sort`, `dir`, `filter_column`, `filter_op`, `filter_value`). |
| `POST /api/v1/databases/{name}/query` | Read-only statement (`{"sql": "..."}`). |
| `POST /api/v1/databases/{name}/tables/{schema}/{table}/rows/edit` | Row changes in one transaction (`{"changes": [...], "confirm": "<name>"}`), or only their SQL with `"dry_run": true`. `root` only. |
| `POST /api/v1/databases/{name}/query/write` | Write statement (`{"sql": "...", "confirm": "<name>"}`), `root` only. |
| `POST /api/v1/databases/{name}/explain` | Query plan (`{"sql": "...", "analyze": false}`). |
| `GET /api/v1/databases/{name}/keys`, `GET /api/v1/databases/{name}/key?key=` | Redis-compatible key browser. |
| `GET`, `DELETE /api/v1/databases/{name}/query-history` | Your statement history. |
| `GET`, `POST /api/v1/databases/{name}/saved-queries`, `DELETE .../{id}` | Your saved statements. |
| `GET`, `POST /api/v1/databases/{name}/sql-schedules`, `DELETE .../{id}` | Your scheduled reads (`{"name": "...", "sql": "...", "cron": "0 3 * * *", "timezone": "UTC"}`). |
| `POST /api/v1/databases/{name}/sql-schedules/write` | Schedule a statement that changes data, with `"confirm": "<name>"`. `root` only. |
| `PATCH .../sql-schedules/{id}` | Change `name`, `cron` or `timezone`. Any other field is refused. |
| `POST .../sql-schedules/{id}/run` | Start one run now. A schedule that changes data needs `{"confirm": "<name>"}` and `root`. Answers `202` with the run, or `409` while a run is going or the last change is unclear. |
| `GET .../sql-schedules/{id}/runs`, `POST .../{id}/pause`, `POST .../{id}/resume` | Runs of one schedule, pause and resume. |

## Security notes

- The console connects over the container's local socket as the database's
  own admin role, so the read-only transaction and the statement guard are the
  protection, not a reduced-privilege role. Do not grant `read:sensitive` to
  principals you would not trust with the data.
- Statement text is stored in your history. Results are never stored or
  logged, except the first rows of each scheduled run (5 by default, 0 turns
  that off), which its creator and administrators can read. Server logs carry only the database name, mode, a literal-free
  fingerprint, duration, and row count.
