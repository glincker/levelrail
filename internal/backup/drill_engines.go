package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/store"
)

// The official mongo and clickhouse entrypoints run a temporary server while
// initialising, so only a database process as PID 1 is the real one.
const finalServerProbe = `case "$(cat /proc/1/comm)" in mongod|clickhouse*) exit 0;; esac; exit 1`

// redisKeyCount prints the keys across all logical databases, and fails while
// the snapshot is still loading so an empty count is never read too early.
func redisKeyCount(cli string) []string {
	// ref: 511fba065cec
	return []string{"sh", "-c", cli + ` info persistence | grep -q '^loading:0' && ` + cli + ` info keyspace | awk -F'[=,]' '/^db/{n+=$2} END{print n+0}'`}
}

// contentCountCmds print one number that proves the restored server answers:
// tables, MongoDB collections, or Redis-protocol keys.
var contentCountCmds = map[string][]string{
	store.EnginePostgres:   {"sh", "-c", `psql --no-password -U "$POSTGRES_USER" -d "$POSTGRES_USER" -tA -c "select count(*) from information_schema.tables where table_schema = 'public'"`},
	store.EngineMySQL:      {"sh", "-c", `mysql -uroot -p"$MYSQL_ROOT_PASSWORD" -N -e "select count(*) from information_schema.tables where table_schema = '$MYSQL_DATABASE'"`},
	store.EngineMariaDB:    {"sh", "-c", `mariadb -uroot -p"$MARIADB_ROOT_PASSWORD" -N -e "select count(*) from information_schema.tables where table_schema = '$MARIADB_DATABASE'"`},
	store.EngineMongoDB:    {"sh", "-c", countCmds[store.EngineMongoDB]},
	store.EngineClickHouse: {"sh", "-c", `exec clickhouse-client --user "$CLICKHOUSE_USER" --password "$CLICKHOUSE_PASSWORD" --query "SELECT count() FROM system.tables WHERE database = '$CLICKHOUSE_DB'"`},
	store.EngineRedis:      redisKeyCount("redis-cli"),
	store.EngineValkey:     redisKeyCount("redis-cli"),
	store.EngineKeyDB:      redisKeyCount("keydb-cli"),
	store.EngineDragonfly:  redisKeyCount("redis-cli"),
}

// scratchSupported reports whether a drill can boot a throwaway server for engine.
func scratchSupported(engine string) bool {
	return contentCountCmds[engine] != nil || store.IsSearchEngine(engine) || engine == store.EngineDocumentDB
}

func scratchEnv(engine, dbName string) map[string]string {
	switch engine {
	case store.EnginePostgres:
		return map[string]string{"POSTGRES_USER": dbName, "POSTGRES_PASSWORD": "drill", "POSTGRES_DB": dbName}
	case store.EngineMySQL:
		return map[string]string{"MYSQL_ROOT_PASSWORD": "drill", "MYSQL_DATABASE": dbName}
	case store.EngineMariaDB:
		return map[string]string{"MARIADB_ROOT_PASSWORD": "drill", "MARIADB_DATABASE": dbName}
	case store.EngineMongoDB:
		return map[string]string{"MONGO_INITDB_ROOT_USERNAME": "drill", "MONGO_INITDB_ROOT_PASSWORD": "drill"}
	case store.EngineClickHouse:
		return map[string]string{"CLICKHOUSE_DB": database.ClickHouseIdent(dbName), "CLICKHOUSE_USER": "drill", "CLICKHOUSE_PASSWORD": "drill"}
	}
	return nil
}

// scratchSpec describes the throwaway server a drill restores into.
func (r *DrillRunner) scratchSpec(name, engine, version, dbName string) docker.ContainerSpec {
	spec := docker.ContainerSpec{Name: name, Image: r.ImageFor(engine, version), Env: scratchEnv(engine, dbName)}
	if engine == store.EngineDragonfly {
		// dump.rdb is where restore writes; one thread fits the scratch memory cap.
		spec.Command = []string{"--dbfilename", "dump", "--proactor_threads", "1"}
	}
	return spec
}

// waitScratchReady covers the engines whose restore path does not wait for a
// server that can be trusted to stay up.
func (r *DrillRunner) waitScratchReady(ctx context.Context, engine, container string) error {
	var probe []string
	switch {
	case engine == store.EngineMongoDB || engine == store.EngineClickHouse:
		probe = []string{"sh", "-c", finalServerProbe}
	case store.IsRedisFamily(engine):
		probe = contentCountCmds[engine]
	default:
		return nil
	}
	return r.pollScratch(ctx, container, func() error {
		_, err := r.execOutput(ctx, container, probe)
		return err
	})
}

func (r *DrillRunner) execOutput(ctx context.Context, container string, cmd []string) (string, error) {
	rc, err := r.Runtime.Exec(ctx, container, cmd)
	if err != nil {
		return "", err
	}
	defer func() { _ = rc.Close() }()
	out, err := io.ReadAll(io.LimitReader(rc, 4096))
	return strings.TrimSpace(string(out)), err
}

// pollScratch retries check until it passes, giving up at once when the
// scratch server has exited: a snapshot it cannot load kills it.
func (r *DrillRunner) pollScratch(ctx context.Context, container string, check func() error) error {
	return pollUntil(ctx, defaultRestoreReadyTimeout, time.Second, func() (bool, error) {
		err := check()
		if err == nil {
			return true, nil
		}
		state, ierr := r.Runtime.InspectByName(ctx, container)
		if ierr == nil && (state == nil || !state.Running) {
			return false, errPermanent{errors.New("the scratch server exited: it could not load the restored data")}
		}
		return false, err
	})
}

func (r *DrillRunner) countContent(ctx context.Context, container, engine string) (int64, error) {
	var n int64
	count := func() error {
		out, err := r.execOutput(ctx, container, contentCountCmds[engine])
		if err != nil {
			return err
		}
		if n, err = strconv.ParseInt(strings.TrimSpace(lastLine(out)), 10, 64); err != nil {
			return fmt.Errorf("unexpected output %q", out)
		}
		return nil
	}
	if !store.IsRedisFamily(engine) {
		err := count()
		return n, err
	}
	// The restart that loads the snapshot returns before the server is serving.
	err := r.pollScratch(ctx, container, count)
	return n, err
}
