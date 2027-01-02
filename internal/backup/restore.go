package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/datamigrate"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/mongoauth"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/store"
)

// redisStopTimeout bounds how long Stop waits for the container to exit
// cleanly during a restore before forcing it.
const redisStopTimeout = 10 * time.Second

// Restorer applies a previously taken dump back onto a live database
// container. Like Dumper, it takes no credentials beyond what the
// container's own environment already provides. Its contract is "the
// restore command exited zero," not "and the data was verified correct
// afterward."
type Restorer interface {
	Restore(ctx context.Context, engine, containerName string, dump io.Reader) error
}

// ContainerRestorer is the real Restorer: it runs each engine's own
// native restore path inside the running container via
// docker.Runtime.ExecWithInput, ContainerDumper's own reasoning plus a
// stdin stream.
type ContainerRestorer struct {
	Runtime docker.Runtime
	// Fences guards restarts of database containers; every production caller sets it.
	Fences database.StartStore
	// ReadyTimeout/ReadyInterval override the engine readiness wait defaults.
	ReadyTimeout  time.Duration
	ReadyInterval time.Duration
}

const (
	defaultRestoreReadyTimeout  = 3 * time.Minute
	defaultRestoreReadyInterval = 2 * time.Second
	envRestoreReadyTimeout      = "APP_RESTORE_READY_TIMEOUT"
)

// ErrRestoredServerDown means the server never answered after loading the restored file,
// so another restore into the same container cannot help.
var ErrRestoredServerDown = errors.New("the server did not come back after loading the restored data")

func restoreReadyTimeout() time.Duration {
	if d, err := time.ParseDuration(os.Getenv(envRestoreReadyTimeout)); err == nil && d > 0 {
		return d
	}
	return defaultRestoreReadyTimeout
}

// PING is refused while a snapshot loads, and key counts read before that are partial.
func redisReadyCmd(probe, cli string) []string {
	return []string{"sh", "-c", probe + ` [ "$(` + cli + ` $RTLS PING)" = PONG ] && ! ` + cli + ` $RTLS INFO persistence | grep -q '^loading:1'`}
}

// initDone fails while an image's init script is still PID 1. Mongo's temporary init server
// answers on 127.0.0.1, so a TCP probe alone passes before the real server is up.
const initDone = `case "$(cat /proc/1/comm)" in bash|docker-entrypoi*|entrypoint.sh) exit 1;; esac; `

// readyCmds probe over TCP: the postgres, mysql and mariadb init servers listen on the
// socket only, so a socket probe would pass just before the real server replaces them.
var readyCmds = map[string][]string{
	store.EnginePostgres:   {"sh", "-c", `exec pg_isready -q -h 127.0.0.1 -U "$POSTGRES_USER"`},
	store.EngineMySQL:      {"sh", "-c", `export MYSQL_PWD="$MYSQL_ROOT_PASSWORD"; exec mysqladmin ping -h 127.0.0.1 -uroot --silent`},
	store.EngineMariaDB:    {"sh", "-c", `export MYSQL_PWD="$MARIADB_ROOT_PASSWORD"; exec mariadb-admin ping -h 127.0.0.1 -uroot --silent`},
	store.EngineMongoDB:    {"sh", "-c", initDone + `exec mongosh --quiet --host 127.0.0.1 --eval '` + mongoAuthJS + `db.adminCommand("ping")'`},
	store.EngineClickHouse: {"sh", "-c", initDone + `exec clickhouse-client --host 127.0.0.1 --user "$CLICKHOUSE_USER" --query "SELECT 1"`},
	store.EngineRedis:      redisReadyCmd(redisTLSProbe, redisCLIBin),
	store.EngineValkey:     redisReadyCmd(redisTLSProbe, redisCLIBin),
	store.EngineKeyDB:      redisReadyCmd(redisTLSProbe, keydbCLIBin),
	store.EngineDragonfly:  redisReadyCmd(dragonflyTLSProbe, redisCLIBin),
}

// waitEngineReady blocks until the database accepts TCP connections, so a
// restore into a container that was only just created does not race the
// server's first-boot initialisation.
func (r *ContainerRestorer) waitEngineReady(ctx context.Context, engine, containerName string) error {
	cmd, ok := readyCmds[engine]
	if engine == store.EngineDocumentDB {
		cmd, ok = documentDBReadyCmd(), true
	}
	if !ok {
		return nil
	}
	timeout, interval := r.ReadyTimeout, r.ReadyInterval
	if timeout <= 0 {
		timeout = restoreReadyTimeout()
	}
	if interval <= 0 {
		interval = defaultRestoreReadyInterval
	}
	deadline := time.Now().Add(timeout)
	for {
		err := drainExec(ctx, r.Runtime, containerName, cmd)
		if err == nil {
			return nil
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("%s in %q not accepting connections after %s: %w", engine, containerName, timeout, err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}
	}
}

// Restore implements Restorer.
func (r *ContainerRestorer) Restore(ctx context.Context, engine, containerName string, in io.Reader) (retErr error) {
	// The exec only sees its stdin end, so a failed read has to fail the restore here.
	dump := &guardedReader{src: in}
	defer func() {
		if retErr == nil && dump.err != nil {
			retErr = fmt.Errorf("backup: restore %s container %q: dump stream failed: %w", engine, containerName, dump.err)
		}
	}()
	ctx, release, lockErr := LockRestore(ctx, containerName)
	if lockErr != nil {
		return lockErr
	}
	defer release()
	if store.IsSearchEngine(engine) {
		return r.restoreSearch(ctx, engine, containerName, dump)
	}
	if !store.EngineSupportsBackups(engine) {
		return fmt.Errorf("backup: restore: %s keeps no data on disk, so it has no backups", engine)
	}
	switch engine {
	case store.EngineDocumentDB:
		if err := r.restoreDocumentDB(ctx, containerName, dump); err != nil {
			return fmt.Errorf("backup: restore documentdb container %q: %w", containerName, err)
		}
		return nil
	case store.EngineRedis:
		return r.restoreRedisLike(ctx, engine, containerName, dump, redisInstallCmd)
	case store.EngineKeyDB:
		return r.restoreRedisLike(ctx, engine, containerName, dump, keydbInstallCmd)
	case store.EngineValkey:
		return r.restoreRedisLike(ctx, engine, containerName, dump, redisInstallCmd)
	case store.EngineDragonfly:
		return r.restoreRedisLike(ctx, engine, containerName, dump, dragonflyInstallCmd)
	case store.EngineNATS:
		return r.restoreNATS(ctx, containerName, dump)
	case store.EngineRabbitMQ:
		return r.restoreRabbitMQ(ctx, containerName, dump)
	}

	var cmd []string
	switch engine {
	case store.EnginePostgres:
		cmd = postgresRestoreCmd
	case store.EngineMySQL:
		cmd = mysqlRestoreCmd
	case store.EngineMongoDB:
		cmd = mongoRestoreCmd
	case store.EngineMariaDB:
		cmd = mariadbRestoreCmd
	case store.EngineClickHouse:
		cmd = clickhouseRestoreCmd
	default:
		return fmt.Errorf("backup: restore: unrecognized engine %q", engine)
	}

	if err := r.waitEngineReady(ctx, engine, containerName); err != nil {
		return fmt.Errorf("backup: restore %s container %q: %w", engine, containerName, err)
	}

	switch engine {
	case store.EnginePostgres, store.EngineMySQL, store.EngineMariaDB:
		rest, skipMain, err := r.restoreExtraDatabases(ctx, engine, containerName, dump.src)
		if err != nil {
			return fmt.Errorf("backup: restore %s container %q: %w", engine, containerName, err)
		}
		if skipMain {
			return nil
		}
		dump.src = rest
	}

	if ctx.Value(emptyTargetKey{}) != nil {
		cmd = mysqlRequireEmpty(engine, cmd)
		if engine == store.EngineMongoDB {
			cmd = mongoRequireEmpty
		}
	}

	if engine == store.EnginePostgres {
		// COMMIT is only sent after a clean end of the dump, so a cut off stream rolls back.
		dump.prelude, dump.suffix = postgresRestoreBegin, "\nCOMMIT;\n"
		if ctx.Value(emptyTargetKey{}) != nil {
			dump.prelude = postgresRequireEmpty + postgresRestoreBegin
		}
		if ctx.Value(restoreSourceKey{}) != nil {
			dump.prelude += postgresReplaceExtras
		}
	}
	rc, err := r.Runtime.ExecWithInput(ctx, containerName, cmd, dump)
	if err != nil {
		return fmt.Errorf("backup: restore %s container %q: %w", engine, containerName, err)
	}
	defer func() {
		_ = rc.Close()
	}()
	// Restore commands write ordinary status text to stdout as they go;
	// this drains it so the exec session reaches EOF and a non-zero exit's
	// real error (assembled from stderr by docker.Client) surfaces here.
	if _, err := io.Copy(io.Discard, rc); err != nil {
		return fmt.Errorf("backup: restore %s container %q: %w", engine, containerName, err)
	}
	return nil
}

// redisCLIBin and keydbCLIBin are the two Redis-protocol-compatible CLI
// binary names restoreRedisLike's cliBin parameter accepts. Dragonfly
// also uses redisCLIBin: its own image ships redis-cli, not a separate
// binary.
const (
	redisCLIBin = "redis-cli"
	keydbCLIBin = "keydb-cli"
)

// redisStagedDump holds the incoming snapshot until it is verified, so a bad one
// never replaces the file the server starts from.
const redisStagedDump = "/data/dump.rdb.restore"

// redisTrimMarker drops the end marker that older piped backups carry: 40 hex
// characters after the RDB footer (0xFF and an 8 byte checksum).
const redisTrimMarker = `s=$(wc -c < "$f" | tr -d ' '); ` +
	`if [ "$s" -gt 49 ] && tail -c 40 "$f" | grep -qx '[0-9a-f]\{40\}' && [ "$(tail -c 49 "$f" | head -c 1 | od -An -tx1 | tr -d ' ')" = ff ]; ` +
	`then head -c $((s - 40)) "$f" > "$f.trim" && mv -f "$f.trim" "$f" || fail "could not trim the end marker"; fi; `

// redisVerifyCmd checks the staged file against the bytes sent ($1) and, where the
// image ships a checker, that this server version can read it.
var redisVerifyCmd = `f=` + redisStagedDump + `; fail() { echo "$1" >&2; rm -f "$f"; exit 1; }; ` +
	`got=$(wc -c < "$f" | tr -d ' '); [ "$got" = "$1" ] || fail "snapshot is cut off: $got of $1 bytes arrived"; ` +
	redisTrimMarker +
	`c=$(command -v redis-check-rdb || command -v valkey-check-rdb || command -v keydb-check-rdb || true); ` +
	`[ -z "$c" ] || out=$("$c" "$f" 2>&1) || fail "this server cannot read the snapshot: $(printf '%s' "$out" | tail -n 8)"`

// redisInstall clears save points before the swap so the shutdown snapshot cannot
// overwrite it. A server on an append only file would ignore the snapshot, so it refuses.
func redisInstall(probe, cli, disable string) []string {
	return []string{"sh", "-c", probe + ` if ` + cli + ` $RTLS CONFIG GET appendonly | grep -q '^yes'; then ` +
		`echo "this server starts from its append only file, so a snapshot would not be loaded" >&2; exit 1; fi; ` +
		cli + ` $RTLS CONFIG SET ` + disable + ` && mv -f ` + redisStagedDump + ` /data/dump.rdb`}
}

var (
	redisInstallCmd = redisInstall(redisTLSProbe, redisCLIBin, `save ""`)
	keydbInstallCmd = redisInstall(redisTLSProbe, keydbCLIBin, `save ""`)
	// Dragonfly's shutdown snapshot is gated by dbfilename rather than a save point.
	dragonflyInstallCmd = redisInstall(dragonflyTLSProbe, redisCLIBin, `dbfilename ""`)
)

type sentReader struct {
	src io.Reader
	n   int64
}

func (c *sentReader) Read(p []byte) (int, error) {
	n, err := c.src.Read(p)
	c.n += int64(n)
	return n, err
}

// restoreRedisLike stages an RDB snapshot, verifies it, then restarts the server
// so it loads the file during its own startup, and waits until it has.
func (r *ContainerRestorer) restoreRedisLike(ctx context.Context, engine, containerName string, dump *guardedReader, installCmd []string) error {
	wrap := func(step string, err error) error {
		return fmt.Errorf("backup: restore %s container %q: %s: %w", engine, containerName, step, err)
	}
	// Refused before the dump is touched: a copy that may not start must not be stopped.
	if err := r.checkStartAllowed(ctx, containerName); err != nil {
		return wrap("start check", err)
	}
	if err := r.waitEngineReady(ctx, engine, containerName); err != nil {
		return wrap("wait for server", err)
	}
	sent := &sentReader{src: dump}
	rc, err := r.Runtime.ExecWithInput(ctx, containerName, redisRestoreWriteCmd, sent)
	if err != nil {
		return wrap("write snapshot", err)
	}
	_, err = io.Copy(io.Discard, rc)
	_ = rc.Close()
	if err == nil {
		err = dump.err // never restart the server onto a cut off snapshot
	}
	if err != nil {
		return wrap("write snapshot", err)
	}
	verify := []string{"sh", "-c", redisVerifyCmd, "sh", strconv.FormatInt(sent.n, 10)}
	if err := drainExec(ctx, r.Runtime, containerName, verify); err != nil {
		return wrap("verify snapshot", err)
	}
	if err := drainExec(ctx, r.Runtime, containerName, installCmd); err != nil {
		return wrap("install snapshot", err)
	}
	if err := r.restartForRestore(ctx, engine, containerName); err != nil {
		return err
	}
	if err := r.waitEngineReady(ctx, engine, containerName); err != nil {
		return wrap("after restart", errors.Join(ErrRestoredServerDown, err))
	}
	return nil
}

// restartForRestore stops and starts a database so it loads the restored files.
func (r *ContainerRestorer) restartForRestore(ctx context.Context, cliBin, containerName string) error {
	state, err := r.Runtime.InspectByName(ctx, containerName)
	if err != nil {
		return fmt.Errorf("backup: restore %s container %q: inspect: %w", cliBin, containerName, err)
	}
	if state == nil {
		return fmt.Errorf("backup: restore %s container %q: not found", cliBin, containerName)
	}

	startCtx, unlock, err := database.LockContainerStart(ctx, r.Fences, r.Runtime, containerName)
	if err != nil {
		return fmt.Errorf("backup: restore %s container %q: %w", cliBin, containerName, err)
	}
	defer unlock()
	if err := r.Runtime.Stop(ctx, state.ID, redisStopTimeout); err != nil {
		return fmt.Errorf("backup: restore %s container %q: stop: %w", cliBin, containerName, err)
	}
	if err := r.Runtime.Start(startCtx, state.ID); err != nil {
		return fmt.Errorf("backup: restore %s container %q: start: %w", cliBin, containerName, err)
	}
	return nil
}

// natsRestoreCmd unpacks beside the live store; the marker tells the boot script
// the archive arrived whole.
var natsRestoreCmd = []string{"sh", "-c", `rm -rf ` + database.NATSRestoreDir + ` && mkdir -p ` + database.NATSRestoreDir + ` && tar -xzf - -C ` + database.NATSRestoreDir + ` && test -d ` + database.NATSRestoreDir + `/jetstream && touch ` + database.NATSRestoreDir + `/.complete`}

var natsDiscardRestoreCmd = []string{"sh", "-c", `rm -rf ` + database.NATSRestoreDir}

// rabbitMQImportCmd merges definitions into the running broker.
var rabbitMQImportCmd = []string{"sh", "-c", `umask 077; cat > /tmp/defs.json && rabbitmqctl -q import_definitions /tmp/defs.json; rc=$?; rm -f /tmp/defs.json; exit $rc`}

func (r *ContainerRestorer) restoreRabbitMQ(ctx context.Context, containerName string, dump io.Reader) error {
	rc, err := r.Runtime.ExecWithInput(ctx, containerName, rabbitMQImportCmd, dump)
	if err != nil {
		return fmt.Errorf("backup: restore rabbitmq container %q: import: %w", containerName, err)
	}
	defer func() { _ = rc.Close() }()
	if _, err := io.Copy(io.Discard, rc); err != nil {
		return fmt.Errorf("backup: restore rabbitmq container %q: import: %w", containerName, err)
	}
	return nil
}

func (r *ContainerRestorer) restoreNATS(ctx context.Context, containerName string, dump *guardedReader) error {
	if err := r.checkStartAllowed(ctx, containerName); err != nil {
		return fmt.Errorf("backup: restore nats container %q: %w", containerName, err)
	}
	rc, err := r.Runtime.ExecWithInput(ctx, containerName, natsRestoreCmd, dump)
	if err != nil {
		return fmt.Errorf("backup: restore nats container %q: unpack: %w", containerName, err)
	}
	_, err = io.Copy(io.Discard, rc)
	_ = rc.Close()
	if err == nil {
		err = dump.err
	}
	if err != nil {
		// A cut off archive must not be swapped in by a later restart.
		_ = drainExec(ctx, r.Runtime, containerName, natsDiscardRestoreCmd)
		return fmt.Errorf("backup: restore nats container %q: unpack: %w", containerName, err)
	}
	return r.restartForRestore(ctx, "nats", containerName)
}

// redisRestoreWriteCmd streams ExecWithInput's stdin straight onto disk
// as the RDB file loaded at the next startup. Engine-agnostic: a plain
// shell redirect, no CLI binary involved.
var redisRestoreWriteCmd = []string{"sh", "-c", "cat > " + redisStagedDump}

// drainExec runs cmd via Exec and discards its output, surfacing only
// whether it failed.
func drainExec(ctx context.Context, rt Runtime, containerName string, cmd []string) error {
	rc, err := rt.Exec(ctx, containerName, cmd)
	if err != nil {
		return err
	}
	defer func() { _ = rc.Close() }()
	_, err = io.Copy(io.Discard, rc)
	return err
}

// postgresRestoreCmd replays the stdin script and stops at the first failing statement, so
// the transaction postgresRestoreBegin opens is rolled back and existing data stays.
var postgresRestoreCmd = []string{"sh", "-c", `exec psql --no-password -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" "$POSTGRES_USER"`}

const postgresRestoreBegin = "BEGIN;\nDROP SCHEMA public CASCADE;\nCREATE SCHEMA public;\n"

// TargetNotEmptyMarker is in the engine error of a restore refused by RequireEmptyTarget.
const TargetNotEmptyMarker = "levelrail: target not empty"

type emptyTargetKey struct{}

// RequireEmptyTarget makes a postgres, mysql, mariadb or mongodb restore fail, changing nothing, if the target holds anything.
func RequireEmptyTarget(ctx context.Context) context.Context {
	return context.WithValue(ctx, emptyTargetKey{}, true)
}

// postgresRequireEmpty opens the restore transaction itself so the check and the drop commit together.
// The BEGIN that follows it only draws a warning.
const postgresRequireEmpty = "BEGIN;\nDO $lr_guard$ BEGIN IF EXISTS (" + datamigrate.PostgresUserObjectsQuery +
	") THEN RAISE EXCEPTION '" + TargetNotEmptyMarker + "'; END IF; END $lr_guard$;\n"

// mysqlRequireEmpty checks and then loads into the database as it is: nothing is dropped, so data
// that arrives after the check survives unless the dump itself replaces that table.
func mysqlRequireEmpty(engine string, cmd []string) []string {
	var client, password, database string
	switch engine {
	case store.EngineMySQL:
		client, password, database = "mysql", "$MYSQL_ROOT_PASSWORD", "$MYSQL_DATABASE" //nolint:gosec // shell variable names, not credentials
	case store.EngineMariaDB:
		client, password, database = "mariadb", "$MARIADB_ROOT_PASSWORD", "$MARIADB_DATABASE" //nolint:gosec // shell variable names, not credentials
	default:
		return cmd
	}
	script := `export MYSQL_PWD="` + password + `"; found=$(` + client + ` -uroot -N -B -e "` + datamigrate.MySQLUserObjectsQuery + `" "` + database + `") || exit 1; ` +
		`if [ -n "$found" ]; then ` + refuseNotEmpty + `; fi; exec ` + client + ` -uroot "` + database + `"`
	return []string{cmd[0], cmd[1], script}
}

// refuseNotEmpty drains the dump first, so the exit status is read instead of a broken pipe.
const refuseNotEmpty = `cat >/dev/null; echo '` + TargetNotEmptyMarker + `' >&2; exit 1`

const mongoHasDataJS = mongoAuthJS + `db.getMongo().getDBNames().forEach(function(n){if(n!=="admin"&&n!=="local"&&n!=="config"&&db.getSiblingDB(n).getCollectionNames().length>0){print("data")}})`

// mongoRequireEmpty loads with no drop step at all, after refusing a target that holds a collection.
var mongoRequireEmpty = []string{"sh", "-c", mongoauth.RootConfig() + `found=$(mongosh --quiet --eval '` + mongoHasDataJS + `') || exit 1; ` +
	`if [ -n "$found" ]; then ` + refuseNotEmpty + `; fi; exec mongorestore --archive --nsExclude "admin.*" --nsExclude "config.*" --nsExclude "local.*" ` + mongoauth.RootFlags}

// postgresReplaceExtras removes what a full backup recreates outside public: other user
// schemas and large objects. Not for imports, which must keep what they did not bring.
const postgresReplaceExtras = `SELECT pg_catalog.lo_unlink(oid) FROM pg_catalog.pg_largeobject_metadata;
DO $lr_reset$
DECLARE s name;
BEGIN
  FOR s IN
    SELECT n.nspname FROM pg_catalog.pg_namespace n
    WHERE n.nspname NOT IN ('information_schema', 'public') AND n.nspname !~ '^pg_'
      AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_depend d WHERE d.classid = 'pg_catalog.pg_namespace'::regclass AND d.objid = n.oid AND d.deptype = 'e')
  LOOP
    EXECUTE pg_catalog.format('DROP SCHEMA IF EXISTS %I CASCADE', s);
  END LOOP;
END
$lr_reset$;
`

// shBacktick is an escaped backtick for use inside a double-quoted sh
// string: SQL identifiers are quoted so database names with hyphens work.
const shBacktick = "\\`"

// mysqlRestoreCmd drops and recreates $MYSQL_DATABASE up front rather
// than relying on mysqldump's own per-table DROP TABLE IF EXISTS
// statements, which don't cover a table created after the backup was
// taken (a real gap TestContainerRestorer_Restore_MySQL_Live caught).
var mysqlRestoreCmd = []string{"sh", "-c", `export MYSQL_PWD="$MYSQL_ROOT_PASSWORD"; mysql -uroot -e "DROP DATABASE IF EXISTS ` + shBacktick + `$MYSQL_DATABASE` + shBacktick + `; CREATE DATABASE ` + shBacktick + `$MYSQL_DATABASE` + shBacktick + `;" && exec mysql -uroot "$MYSQL_DATABASE"`}

// mariadbRestoreCmd is mysqlRestoreCmd's MariaDB counterpart: the mariadb
// client and MARIADB_* env vars, since MariaDB 11's image removes the
// mysql client binary entirely.
var mariadbRestoreCmd = []string{"sh", "-c", `export MYSQL_PWD="$MARIADB_ROOT_PASSWORD"; mariadb -uroot -e "DROP DATABASE IF EXISTS ` + shBacktick + `$MARIADB_DATABASE` + shBacktick + `; CREATE DATABASE ` + shBacktick + `$MARIADB_DATABASE` + shBacktick + `;" && exec mariadb -uroot "$MARIADB_DATABASE"`}

// mongoRestoreCmd first drops every non-system database so a collection or
// database created after the backup was taken does not survive restore,
// then feeds mongoDumpCmd's own --archive output into mongorestore --drop.
// --drop alone is not enough: it only drops collections that are present in
// the archive, so anything added post-backup would otherwise pass through
// untouched, which is the exact gap this command closes.
//
// The restore skips admin, config and local: the archive carries the source
// database's users, and restoring them into a restore-as-new target replaced
// its own root credentials with the source's, locking the platform out.
// The mongosh eval only ever calls dropDatabase() on names outside
// {admin, config, local}, MongoDB's own reserved system databases. admin
// holds user credentials and roles, config and local hold replication and
// cluster metadata; dropping any of them would break authentication or
// cluster state rather than restore user data, so this exclusion list is
// never optional and must never be narrowed or removed.
var mongoRestoreCmd = []string{"sh", "-c", mongoauth.RootConfig() + `mongosh --quiet --eval '` + mongoAuthJS + `db.getMongo().getDBNames().forEach(function(n){if(n!=="admin"&&n!=="local"&&n!=="config"){db.getSiblingDB(n).dropDatabase()}})' && mongorestore --archive --drop --nsExclude "admin.*" --nsExclude "config.*" --nsExclude "local.*" ` + mongoauth.RootFlags}

// clickhouseRestoreCmd drops and recreates $CLICKHOUSE_DB (same
// full-replace reasoning as mysqlRestoreCmd), then reconnects with it as
// default so the dump's unqualified INSERT INTO statements resolve.
var clickhouseRestoreCmd = []string{"sh", "-c", `clickhouse-client --user "$CLICKHOUSE_USER" --query "DROP DATABASE IF EXISTS ` + shBacktick + `$CLICKHOUSE_DB` + shBacktick + `; CREATE DATABASE ` + shBacktick + `$CLICKHOUSE_DB` + shBacktick + `" && exec clickhouse-client --user "$CLICKHOUSE_USER" --database "$CLICKHOUSE_DB"`}

// checkStartAllowed fails early when the restart this restore needs would be refused.
func (r *ContainerRestorer) checkStartAllowed(ctx context.Context, containerName string) error {
	_, unlock, err := database.LockContainerStart(ctx, r.Fences, r.Runtime, containerName)
	if err != nil {
		return err
	}
	unlock()
	return nil
}
