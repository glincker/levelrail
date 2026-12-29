package datamigrate

import (
	"fmt"
	"strconv"

	"github.com/glincker/levelrail/internal/mongoauth"
)

// Source credentials reach the helper container as environment variables
// only, never inside a command line, so they stay out of exec arguments.
const (
	envHost     = "SRC_HOST"
	envPort     = "SRC_PORT"
	envUser     = "SRC_USER"
	envPassword = "SRC_PASSWORD"
	envDatabase = "SRC_DB"
	envAuthDB   = "SRC_AUTHDB"
	envTLS      = "SRC_TLS"
	envSSLMode  = "SRC_SSLMODE"
)

// pgTLS applies the source's libpq sslmode (require when unset) and, for the
// verifying modes, trusts the helper image's system CA bundle.
const pgTLS = `if [ -n "$SRC_TLS" ]; then export PGSSLMODE="${SRC_SSLMODE:-require}"; case "$SRC_SSLMODE" in verify-ca|verify-full) export PGSSLROOTCERT=system;; esac; fi`

const sqlBacktick = "\\`"

// pgReadOnly makes every Postgres session the helper opens refuse writes.
const pgReadOnly = `export PGOPTIONS="-c default_transaction_read_only=on"`

// helperEnv is the environment of the helper container that reads the source.
func helperEnv(s Source) map[string]string {
	env := map[string]string{
		envHost:     s.Host,
		envPort:     strconv.Itoa(s.Port),
		envUser:     s.User,
		envPassword: s.Password,
		envDatabase: s.Database,
		envAuthDB:   s.AuthDatabase,
	}
	if s.TLS {
		env[envTLS] = "1"
	}
	if s.SSLMode != "" {
		env[envSSLMode] = s.SSLMode
	}
	return env
}

// pgCountQuery lists every base table with its exact row count.
const pgCountQuery = `SELECT table_schema || '.' || table_name, (xpath('/row/c/text()', query_to_xml(format('select count(*) as c from %I.%I', table_schema, table_name), false, true, '')))[1]::text FROM information_schema.tables WHERE table_type = 'BASE TABLE' AND table_schema NOT IN ('pg_catalog', 'information_schema') ORDER BY 1;`

const mongoCountJS = `var only = (typeof process !== "undefined" && process.env.SRC_DB) || ""; db.getMongo().getDBNames().forEach(function (n) { if (n === "admin" || n === "local" || n === "config") { return; } if (only !== "" && n !== only) { return; } var d = db.getSiblingDB(n); d.getCollectionNames().forEach(function (c) { print(n + "." + c + "|" + d.getCollection(c).countDocuments({})); }); });`

// DumpCommand streams a logical dump of the source on stdout. It runs in the
// helper container, where the SRC_* variables are set.
func DumpCommand(engine string) ([]string, error) {
	var script string
	switch engine {
	case EnginePostgres:
		script = `export PGHOST="$SRC_HOST" PGPORT="$SRC_PORT" PGUSER="$SRC_USER" PGPASSWORD="$SRC_PASSWORD" PGDATABASE="$SRC_DB" PGCONNECT_TIMEOUT=20
` + pgReadOnly + `
` + pgTLS + `
exec pg_dump --no-password --no-owner --no-privileges`
	case EngineMySQL:
		script = `export MYSQL_PWD="$SRC_PASSWORD"
ssl=""; if [ -n "$SRC_TLS" ]; then ssl="--ssl-mode=REQUIRED"; fi
exec mysqldump --protocol=tcp -h"$SRC_HOST" -P"$SRC_PORT" -u"$SRC_USER" $ssl --single-transaction --routines --no-tablespaces --column-statistics=0 "$SRC_DB"`
	case EngineMariaDB:
		script = `export MYSQL_PWD="$SRC_PASSWORD"
ssl=""; if [ -n "$SRC_TLS" ]; then ssl="--ssl"; fi
exec mariadb-dump --protocol=tcp -h"$SRC_HOST" -P"$SRC_PORT" -u"$SRC_USER" $ssl --single-transaction --routines --no-tablespaces "$SRC_DB"`
	case EngineMongoDB:
		script = mongoauth.ConfigFile("SRC_PASSWORD") + `set -- --host "$SRC_HOST" --port "$SRC_PORT" --authenticationDatabase "${SRC_AUTHDB:-admin}"
if [ -n "$SRC_USER" ]; then set -- "$@" --username "$SRC_USER" --config "$MONGO_CONF"; fi
if [ -n "$SRC_DB" ]; then set -- "$@" --db "$SRC_DB"; fi
if [ -n "$SRC_TLS" ]; then set -- "$@" --tls; fi
mongodump --archive "$@"`
	case EngineRedis, EngineValkey:
		script = `if [ -n "$SRC_PASSWORD" ]; then export REDISCLI_AUTH="$SRC_PASSWORD"; fi
set -- -h "$SRC_HOST" -p "$SRC_PORT"
if [ -n "$SRC_USER" ]; then set -- "$@" --user "$SRC_USER"; fi
if [ -n "$SRC_TLS" ]; then set -- "$@" --tls; fi
f=$(mktemp) || exit 1; trap 'rm -f "$f"' EXIT
redis-cli "$@" --rdb "$f" >&2 && cat "$f"`
	default:
		return nil, fmt.Errorf("copying data is not supported for engine %q", engine)
	}
	return []string{"sh", "-c", script}, nil
}

// SourceCountCommand prints "name|count" lines for the source, run in the helper.
func SourceCountCommand(engine string) ([]string, error) {
	var script string
	switch engine {
	case EnginePostgres:
		script = `export PGHOST="$SRC_HOST" PGPORT="$SRC_PORT" PGUSER="$SRC_USER" PGPASSWORD="$SRC_PASSWORD" PGDATABASE="$SRC_DB" PGCONNECT_TIMEOUT=20
` + pgReadOnly + `
` + pgTLS + `
psql --no-password -At -F '|' -v ON_ERROR_STOP=1 <<'SQL'
` + pgCountQuery + `
SQL`
	case EngineMySQL:
		script = mysqlCountScript(`export MYSQL_PWD="$SRC_PASSWORD"
ssl=""; if [ -n "$SRC_TLS" ]; then ssl="--ssl-mode=REQUIRED"; fi
q() { mysql --protocol=tcp -h"$SRC_HOST" -P"$SRC_PORT" -u"$SRC_USER" $ssl -N -B "$@" "$SRC_DB"; }`)
	case EngineMariaDB:
		script = mysqlCountScript(`export MYSQL_PWD="$SRC_PASSWORD"
ssl=""; if [ -n "$SRC_TLS" ]; then ssl="--ssl"; fi
q() { mariadb --protocol=tcp -h"$SRC_HOST" -P"$SRC_PORT" -u"$SRC_USER" $ssl -N -B "$@" "$SRC_DB"; }`)
	case EngineMongoDB:
		script = `set -- --quiet --host "$SRC_HOST" --port "$SRC_PORT"
if [ -n "$SRC_TLS" ]; then set -- "$@" --tls; fi
exec mongosh "$@" --eval '` + mongoauth.RemoteJS("SRC") + mongoCountJS + `'`
	case EngineRedis, EngineValkey:
		script = `if [ -n "$SRC_PASSWORD" ]; then export REDISCLI_AUTH="$SRC_PASSWORD"; fi
set -- -h "$SRC_HOST" -p "$SRC_PORT"
if [ -n "$SRC_USER" ]; then set -- "$@" --user "$SRC_USER"; fi
if [ -n "$SRC_TLS" ]; then set -- "$@" --tls; fi
n=$(redis-cli "$@" DBSIZE) || exit 1
printf 'keys|%s\n' "$n"`
	default:
		return nil, fmt.Errorf("copying data is not supported for engine %q", engine)
	}
	return []string{"sh", "-c", script}, nil
}

// PostgresUserObjectsQuery names everything a user made: an import drops the public schema, so a
// view or function alone is data too. Extension members other than tables are the image's own.
const PostgresUserObjectsQuery = `SELECT o.label, 1 FROM (
SELECT n.nspname || '.' || c.relname AS label, n.nspname, 'pg_catalog.pg_class'::regclass AS cls, c.oid, c.relkind IN ('r', 'p') AS is_table FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace WHERE c.relkind IN ('r', 'p', 'v', 'm', 'S', 'f')
UNION ALL SELECT n.nspname || '.' || p.proname, n.nspname, 'pg_catalog.pg_proc'::regclass, p.oid, false FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace
UNION ALL SELECT n.nspname || '.' || t.typname, n.nspname, 'pg_catalog.pg_type'::regclass, t.oid, false FROM pg_catalog.pg_type t JOIN pg_catalog.pg_namespace n ON n.oid = t.typnamespace WHERE t.typtype IN ('d', 'e', 'r')
UNION ALL SELECT 'largeobject.' || l.oid, 'public', 'pg_catalog.pg_largeobject'::regclass, l.oid, false FROM pg_catalog.pg_largeobject_metadata l
) o WHERE o.nspname <> 'information_schema' AND o.nspname !~ '^pg_' AND (o.is_table OR NOT EXISTS (SELECT 1 FROM pg_catalog.pg_depend d WHERE d.classid = o.cls AND d.objid = o.oid AND d.deptype = 'e'))`

// mysqlObjectsQuery counts views, routines and events as data, not only base tables.
const mysqlObjectsQuery = `SELECT CONCAT(TABLE_NAME, '|1') FROM information_schema.TABLES WHERE TABLE_SCHEMA = DATABASE() ` +
	`UNION ALL SELECT CONCAT(ROUTINE_NAME, '|1') FROM information_schema.ROUTINES WHERE ROUTINE_SCHEMA = DATABASE() ` +
	`UNION ALL SELECT CONCAT(EVENT_NAME, '|1') FROM information_schema.EVENTS WHERE EVENT_SCHEMA = DATABASE()`

// MySQLUserObjectsQuery lists what an import would overwrite on mysql and mariadb.
const MySQLUserObjectsQuery = mysqlObjectsQuery

// TargetEmptinessCommand prints one "name|count" line per thing an import would overwrite. Redis sums
// the keys of every logical database, so data held only in db 1 or higher still counts as data.
func TargetEmptinessCommand(engine string) ([]string, error) {
	switch engine {
	case EnginePostgres:
		return []string{"sh", "-c", `psql --no-password -At -F '|' -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" "$POSTGRES_USER" <<'SQL'
` + PostgresUserObjectsQuery + `;
SQL`}, nil
	case EngineMySQL:
		return []string{"sh", "-c", `export MYSQL_PWD="$MYSQL_ROOT_PASSWORD"
exec mysql -uroot -N -B -e "` + mysqlObjectsQuery + `" "$MYSQL_DATABASE"`}, nil
	case EngineMariaDB:
		return []string{"sh", "-c", `export MYSQL_PWD="$MARIADB_ROOT_PASSWORD"
exec mariadb -uroot -N -B -e "` + mysqlObjectsQuery + `" "$MARIADB_DATABASE"`}, nil
	}
	if !isRedisFamily(engine) {
		return TargetCountCommand(engine)
	}
	script := `RTLS=""; if [ -f /certs/tls.crt ]; then RTLS="--tls --insecure -p 6380"; fi
info=$(redis-cli $RTLS INFO keyspace) || exit 1
# Anything but a real keyspace reply (LOADING, NOAUTH, empty) must not read as an empty target.
if ! printf '%s\n' "$info" | grep -q '^# Keyspace'; then printf 'keys|unknown\n'; exit 0; fi
n=0
for k in $(printf '%s\n' "$info" | sed -n 's/^db[0-9][0-9]*:keys=\([0-9][0-9]*\).*/\1/p'); do n=$((n+k)); done
printf 'keys|%s\n' "$n"`
	return []string{"sh", "-c", script}, nil
}

// TargetCountCommand is SourceCountCommand for the managed database, run in its
// own container where the engine's own credential variables are already set.
func TargetCountCommand(engine string) ([]string, error) {
	var script string
	switch engine {
	case EnginePostgres:
		script = `psql --no-password -At -F '|' -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" "$POSTGRES_USER" <<'SQL'
` + pgCountQuery + `
SQL`
	case EngineMySQL:
		script = mysqlCountScript(`export MYSQL_PWD="$MYSQL_ROOT_PASSWORD"
q() { mysql -uroot -N -B "$@" "$MYSQL_DATABASE"; }`)
	case EngineMariaDB:
		script = mysqlCountScript(`export MYSQL_PWD="$MARIADB_ROOT_PASSWORD"
q() { mariadb -uroot -N -B "$@" "$MARIADB_DATABASE"; }`)
	case EngineMongoDB:
		script = `exec mongosh --quiet --host 127.0.0.1 --eval '` + mongoauth.RootJS + mongoCountJS + `'`
	case EngineRedis, EngineValkey:
		script = `RTLS=""; if [ -f /certs/tls.crt ]; then RTLS="--tls --insecure -p 6380"; fi
n=$(redis-cli $RTLS DBSIZE) || exit 1
printf 'keys|%s\n' "$n"`
	default:
		return nil, fmt.Errorf("copying data is not supported for engine %q", engine)
	}
	return []string{"sh", "-c", script}, nil
}

// mysqlCountScript defines q (a mysql client bound to the right server) via
// prelude, then prints "table|count" for every base table.
func mysqlCountScript(prelude string) string {
	return prelude + `
tables=$(q -e 'SHOW FULL TABLES WHERE Table_type = "BASE TABLE"') || exit 1
printf '%s\n' "$tables" | cut -f1 | while IFS= read -r t; do
  [ -n "$t" ] || continue
  n=$(q -e "SELECT COUNT(*) FROM ` + sqlBacktick + `$t` + sqlBacktick + `") || exit 1
  printf '%s|%s\n' "$t" "$n"
done`
}
