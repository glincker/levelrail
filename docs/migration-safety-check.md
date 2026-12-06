---
title: "Migration safety check"
description: "Warn about, or block, database migrations that destroy data or lock large tables."
"og:url": "https://docs.levelrail.com/migration-safety-check"
---

The migration safety check reads SQL text and points out statements that destroy data or lock a table, with the safer form for each one. It never connects to a database and never runs the SQL.

## Check SQL files

```bash
levelrail-cli databases lint migrations/*.sql
levelrail-cli databases lint --fail-on critical migrations/0042.sql
cat migration.sql | levelrail-cli databases lint --dialect mysql -
```

The command runs locally, so it needs no server or token. By default it only reports and exits `0`. For CI, add `--fail-on warn` (any finding) or `--fail-on critical` (data loss and certain failures) to exit `1`. Put flags before the file names. `--json` prints the findings as JSON.

## API

`POST /api/v1/database-migrations/lint` with `{"sql": "...", "dialect": "postgres"}` returns the findings and the instance's current mode. It needs read access. The SQL is not executed or stored, and string literals are replaced in the returned statement text.

## What it finds

| Finding | Severity |
| --- | --- |
| `drop_table`, `drop_database` (also `DROP SCHEMA`), `drop_column`, `drop_partition`, `truncate` | critical |
| `delete_without_where`, `update_without_where` | critical |
| `not_null_without_default` (new `NOT NULL` column with no default) | critical |
| `concurrently_in_transaction` | critical |
| `index_not_concurrent` (Postgres `CREATE INDEX`, `DROP INDEX`, `REINDEX`) | warn |
| `column_type_change`, `set_not_null`, `table_rewrite`, `constraint_validation_lock` | warn |
| `unparsed` (an unclosed comment or quote, `COPY FROM stdin` without its `\.` line, a statement too long to check, or one that does not start with a keyword) | warn |

Tables created earlier in the same script are skipped, because they are empty. MySQL and MariaDB executable comments (`/*! */`, `/*M! */`) are checked.

## At deploy time

The control plane only sees SQL that is written inline in an app's pre-deploy command, for example `psql "$DATABASE_URL" -c "ALTER TABLE users DROP COLUMN legacy"` or `mysql -e "..."`. SQL in `.sql` files, scripts and migration tools (`rails db:migrate`, `prisma migrate deploy` and the like) lives inside the image and is not checked at deploy time. Lint those files in CI with the command above.

The same check runs on an app's release command (Procfile or app spec) when it calls `psql`, `mysql` or `mariadb` inline, including through `sh -c`.

The runtime setting `databases.migration_lint_mode` controls what happens to inline SQL:

- `warn` (default): the command runs. A manual image deploy records a note on the deploy (a deploy held for approval records it on the app timeline), and the hook run output lists the findings.
- `block`: a new manual image deploy is refused with HTTP 409. On other paths the pre-deploy command is not run, the hook fails and the previous release keeps serving. A blocked release command marks the release failed; retry it after changing the command or the mode.
- `off`: no check at deploy time.

Block mode keeps released versions recoverable. A release is identified by the image ID it runs (or a digest pinned reference), never by a tag alone:

- The release served on this app and this exact command already succeeded for it: the command runs as usual. This covers rollbacks and containers re-created after a crash or host loss.
- The release served on this app but not with this command (the hook changed, or it ran before this record existed): the command is skipped, the release still starts, and the hook run shows it was not run.
- Anything else, including a tag that now points at different content or an image whose ID is unknown: the command is refused.

An image rebuilt for another CPU architecture has a different image ID unless the deploy is digest pinned. If the saved mode cannot be read, a command with findings is treated as in block mode.

Change it in the dashboard under runtime settings, or:

```bash
levelrail-cli settings runtime set databases.migration_lint_mode block
```

`APP_MIGRATION_LINT_MODE` only seeds the default. A saved setting applies to the next deploy without a restart. `databases.migration_lint_max_bytes` limits the SQL the API accepts, `databases.migration_lint_max_findings` stops a check after that many findings, and `databases.migration_lint_concurrency` limits running checks per caller.

## Limits

- At deploy time only SQL in `psql -c`, `mysql -e` and similar arguments is read, including through `sh -c`, `su -c`, `eval` and `$'...'` quoting, three levels deep. Not read: heredocs and here-strings, SQL piped in (`echo ... | psql`), input redirects, `-f` files, scripts, `ssh`, `xargs` with SQL from input, encoded text and other language runtimes. Block mode is a guard against mistakes, not against someone trying to get around it.
- A `-c` value that is a variable or command substitution cannot be read and is reported as `unparsed`.
- It reads text only, so it cannot know how large a table is or whether it holds rows.
- SQL inside function bodies, `DO` blocks, dollar quoted text and strings is not inspected.
- It is a keyword level check, not a full SQL parser. A clean result is not a proof that a migration is safe. Combine it with [pre-deploy snapshots](predeploy-snapshot.md) and test on a [database branch](database-branch-per-pull-request.md).
