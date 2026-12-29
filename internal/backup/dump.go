package backup

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/mongoauth"
	"github.com/glincker/levelrail/internal/store"
)

// ContainerDumper is the real Dumper: it runs each engine's own native
// dump tool inside the already-running database container via
// docker.Runtime.Exec, so this process never needs its own copy of
// pg_dump/mysqldump/etc. and the database never needs a network port
// exposed anywhere reachable.
type ContainerDumper struct {
	Runtime docker.Runtime
	// SearchTaskTimeout/SearchPollInterval override the snapshot wait for
	// the HTTP API search engines.
	SearchTaskTimeout  time.Duration
	SearchPollInterval time.Duration
}

// Dump implements Dumper.
func (d *ContainerDumper) Dump(ctx context.Context, engine, containerName string) (io.ReadCloser, error) {
	if store.IsSearchEngine(engine) {
		return d.dumpSearch(ctx, engine, containerName)
	}
	if engine == store.EngineDocumentDB {
		return d.dumpDocumentDB(ctx, containerName)
	}
	if engine == store.EngineDynamoDB {
		return nil, fmt.Errorf("backup: dump: %s backups are not supported yet", engine)
	}
	if !store.EngineSupportsBackups(engine) {
		return nil, fmt.Errorf("backup: dump: %s keeps no data on disk, so it has no backups", engine)
	}
	if s, ok := sqlDumpFor(engine); ok {
		rc, err := d.dumpSQL(ctx, containerName, s)
		if err != nil {
			return nil, fmt.Errorf("backup: dump %s container %q: %w", engine, containerName, err)
		}
		return rc, nil
	}
	var cmd []string
	switch engine {
	case store.EngineRedis, store.EngineValkey:
		cmd = redisDumpCmd
	case store.EngineMongoDB:
		cmd = mongoDumpCmd
	case store.EngineKeyDB:
		cmd = keydbDumpCmd
	case store.EngineDragonfly:
		cmd = dragonflyDumpCmd
	case store.EngineClickHouse:
		cmd = clickhouseDumpCmd
	case store.EngineNATS:
		cmd = natsDumpCmd
	case store.EngineRabbitMQ:
		cmd = rabbitMQDumpCmd
	default:
		// A genuinely unknown engine, not a known-but-unsupported one: this
		// is the complete list internal/reconcile/database's controller
		// itself recognizes, so reaching this branch means engine came from
		// somewhere that skipped that validation.
		return nil, fmt.Errorf("backup: dump: unrecognized engine %q", engine)
	}

	rc, err := d.Runtime.Exec(ctx, containerName, cmd)
	if err != nil {
		return nil, fmt.Errorf("backup: dump %s container %q: %w", engine, containerName, err)
	}
	return rc, nil
}

// natsDumpCmd archives the JetStream store while the server runs: a file copy, so
// messages published during the archive may be missing from it.
var natsDumpCmd = []string{"sh", "-c", `exec tar -czf - -C /data jetstream`}

// rabbitMQDumpCmd exports definitions (users, vhosts, queues, exchanges, bindings,
// policies). Messages are not part of them.
var rabbitMQDumpCmd = []string{"sh", "-c", `exec rabbitmqctl -q export_definitions - --format=json`}

// postgresDumpCmd authenticates off $POSTGRES_USER alone: the controller
// never sets POSTGRES_DB, so the official image defaults the database
// name to the role name, and a docker exec session is always a local
// (trust-authenticated) connection so no password is needed. Run via
// "exec" so the shell expands $POSTGRES_USER and then gets replaced by
// pg_dump itself, not left running as a parent process.
//
// --no-owner/--no-privileges: restore-as-new targets a database whose role has
// a different name, and OWNER TO/GRANT lines naming the source role abort it.
var postgresDumpCmd = []string{"sh", "-c", `exec pg_dump --no-password --no-owner --no-privileges -U "$POSTGRES_USER" "$POSTGRES_USER"`}

// mysqlDumpCmd authenticates as root using $MYSQL_ROOT_PASSWORD, mandatory
// for the official image to start at all. Scoped to $MYSQL_DATABASE
// rather than --all-databases so this doesn't pull in mysql's own
// internal system schemas. Routines and events are off by default and would be lost on restore.
var mysqlDumpCmd = []string{"sh", "-c", `export MYSQL_PWD="$MYSQL_ROOT_PASSWORD"; exec mysqldump -uroot --routines --events "$MYSQL_DATABASE"`}

// redisDumpCmd streams a live RDB snapshot via redis-cli's own --rdb -
// flag, which uses Redis's SYNC command internally for a consistent
// snapshot with no separate BGSAVE-then-wait dance. redis-cli writes its
// own progress text to stderr, never stdout, so piping stdout yields only
// the raw RDB bytes. No auth flag: this controller never configures a
// Redis password.
//
// With TLS on, the server has no plaintext port, so the shell switches to
// the TLS port when the certs volume is mounted (loopback, issuer unchecked).
var redisDumpCmd = rdbDumpCmd(redisCLIBin)

// rdbDumpCmd goes through a file: piped to stdout, redis-cli cannot trim the 40
// byte end marker of a diskless sync, and Redis 8 then refuses to load the file.
func rdbDumpCmd(cli string) []string {
	return []string{"sh", "-c", redisTLSProbe + ` f=$(mktemp) || exit 1; trap 'rm -f "$f"' EXIT; ` +
		cli + ` $RTLS --rdb "$f" >&2 && cat "$f"`}
}

// redisTLSProbe sets RTLS to the redis-cli flags for the TLS-only port
// (6380) when the controller mounted its certs, empty otherwise.
const redisTLSProbe = `RTLS=""; [ -f /certs/tls.crt ] && RTLS="--tls --insecure -p 6380";`

// mongoDumpCmd authenticates as the root user the official image's
// entrypoint creates from $MONGO_INITDB_ROOT_USERNAME/PASSWORD.
// --archive with no path streams the archive format to stdout instead of
// a directory of BSON files.
// The password goes through a private file, never an argument.
var mongoDumpCmd = []string{"sh", "-c", mongoauth.RootConfig() + `mongodump --archive ` + mongoauth.RootFlags}

// mariadbDumpCmd is mysqlDumpCmd's MariaDB counterpart: mariadb-dump, not
// mysqldump, because MariaDB 11's official image removes the mysqldump
// binary entirely.
var mariadbDumpCmd = []string{"sh", "-c", `export MYSQL_PWD="$MARIADB_ROOT_PASSWORD"; exec mariadb-dump -uroot --routines --events "$MARIADB_DATABASE"`}

// keydbDumpCmd is redisDumpCmd's exact counterpart for KeyDB: same --rdb -
// mechanism, keydb-cli because the eqalpha/keydb image ships its own CLI
// binary under that name rather than redis-cli.
var keydbDumpCmd = rdbDumpCmd(keydbCLIBin)

// dragonflyDumpCmd cannot reuse redisDumpCmd's --rdb - streaming: unlike
// Redis, Dragonfly's SAVE/BGSAVE default to its own DF snapshot format,
// not RDB, so this forces RDB explicitly via SAVE's own format argument
// (a synchronous, blocking snapshot) to a fixed filename, then reads that
// file back. Dragonfly ships redis-cli for Redis-protocol compatibility.
// SAVE's own "OK" reply is redirected away from stdout, or it lands ahead
// of the RDB bytes cat writes next and corrupts the magic header.
var dragonflyDumpCmd = []string{"sh", "-c", dragonflyTLSProbe + " redis-cli $RTLS SAVE RDB dump.rdb > /dev/null && exec cat /data/dump.rdb"}

// dragonflyTLSProbe is redisTLSProbe for Dragonfly, which serves TLS on its one port. Its
// redis-cli 6 has no --insecure, so the self-signed certificate is trusted as its own CA.
// The password reaches redis-cli through REDISCLI_AUTH set on the container.
const dragonflyTLSProbe = `RTLS=""; [ -f /certs/tls.crt ] && RTLS="--tls --cacert /certs/tls.crt";`

// clickhouseDumpCmd dumps each table's DDL plus rows as INSERT
// statements rather than native BACKUP/RESTORE, which needs a
// server-side named backup disk this controller never provisions. The DDL's
// own database qualifier is stripped so a restore into a database with a
// different name (restore-as-new) lands in that database.
var clickhouseDumpCmd = []string{"sh", "-c",
	"set -e\n" +
		// Listed into a variable first: set -e ignores a failure inside a for word list.
		"tables=$(clickhouse-client --user \"$CLICKHOUSE_USER\" --query \"SHOW TABLES FROM " + shBacktick + "$CLICKHOUSE_DB" + shBacktick + "\")\n" +
		"for t in $tables; do\n" +
		"  ddl=$(clickhouse-client --user \"$CLICKHOUSE_USER\" --query \"SHOW CREATE TABLE " + shBacktick + "$CLICKHOUSE_DB" + shBacktick + "." + shBacktick + "$t" + shBacktick + "\" --format TSVRaw)\n" +
		"  printf '%s\\n' \"$ddl\" | sed -E \"s/(^|[^A-Za-z0-9_])" + shBacktick + "?$CLICKHOUSE_DB" + shBacktick + "?\\\\./\\\\1/g\"\n" +
		"  printf ';\\n'\n" +
		"  clickhouse-client --user \"$CLICKHOUSE_USER\" --query \"SELECT * FROM " + shBacktick + "$CLICKHOUSE_DB" + shBacktick + "." + shBacktick + "$t" + shBacktick + " SETTINGS output_format_sql_insert_table_name = '$t' FORMAT SQLInsert\"\n" +
		"done",
}
