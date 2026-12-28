package api

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"

	"github.com/glincker/levelrail/internal/dbaccess"
	"github.com/glincker/levelrail/internal/store"
)

const errUsersEngine = "database users are managed for PostgreSQL, MySQL, MariaDB, MongoDB, Redis and Valkey databases"

func engineHasUsers(engine string) bool {
	// ref: 5546bdff9cbd
	switch engine {
	case store.EnginePostgres, store.EngineMySQL, store.EngineMariaDB, store.EngineMongoDB, store.EngineRedis, store.EngineValkey:
		return true
	}
	return false
}

func engineLimitsConnections(engine string) bool {
	return engine == store.EnginePostgres || engine == store.EngineMySQL || engine == store.EngineMariaDB
}

// databaseUserManager picks the login manager of a database's engine.
func (rt *Router) databaseUserManager(d *store.DesiredDatabase, x dbaccess.Exec, containerID string) (dbaccess.UserManager, bool) {
	switch d.Engine {
	case store.EnginePostgres:
		return dbaccess.Postgres{Exec: x, ContainerID: containerID, Admin: d.Name, Database: d.Name}, true
	case store.EngineMySQL, store.EngineMariaDB:
		return dbaccess.MySQL{Exec: x, ContainerID: containerID, Database: d.Name, MariaDB: d.Engine == store.EngineMariaDB}, true
	case store.EngineMongoDB:
		return dbaccess.Mongo{Exec: x, ContainerID: containerID, Database: d.Name}, true
	case store.EngineRedis, store.EngineValkey:
		st, ok := rt.dbAccess.(dbaccess.RedisStore)
		if !ok {
			return nil, false
		}
		return dbaccess.Redis{Exec: x, ContainerID: containerID, Database: d.Name, Ledger: dbaccess.RedisLedgerAdapter{Store: st}}, true
	}
	return nil, false
}

// dbUserTarget resolves a database's running container into a login manager,
// writing the error response itself on failure.
func (rt *Router) dbUserTarget(w http.ResponseWriter, r *http.Request) (dbaccess.UserManager, *store.DesiredDatabase, bool) {
	if rt.dbAccess == nil {
		writeError(w, http.StatusNotImplemented, errDatabaseAccessOff)
		return nil, nil, false
	}
	desired, ok := rt.dbAccessDatabase(w, r)
	if !ok {
		return nil, nil, false
	}
	if !engineHasUsers(desired.Engine) {
		writeError(w, http.StatusBadRequest, errUsersEngine)
		return nil, desired, false
	}
	if rt.execRuntime == nil {
		writeError(w, http.StatusNotImplemented, "exec is not configured on this control plane")
		return nil, desired, false
	}
	nodeRuntime, state, ok := rt.resolveDatabaseExecContainer(w, r, desired.Name, desired.NodeID)
	if !ok {
		return nil, desired, false
	}
	users, ok := rt.databaseUserManager(desired, nodeRuntime, state.ID)
	if !ok {
		writeError(w, http.StatusNotImplemented, errDatabaseAccessOff)
		return nil, desired, false
	}
	return users, desired, true
}

// databaseUserURL is the connection string of one login.
func databaseUserURL(engine, user, password, host string, port int, db, sslmode string) string {
	u := url.URL{User: url.UserPassword(user, password), Host: net.JoinHostPort(host, strconv.Itoa(port))}
	switch engine {
	case store.EnginePostgres:
		return postgresURL(user, password, host, port, db, sslmode)
	case store.EngineMySQL, store.EngineMariaDB:
		u.Scheme, u.Path = "mysql", "/"+db
	case store.EngineMongoDB:
		u.Scheme, u.Path = "mongodb", "/"+db
		u.RawQuery = url.Values{"authSource": {"admin"}}.Encode()
	default:
		u.Scheme = "redis"
	}
	return u.String()
}

// RestoreRedisUsers re-creates managed Redis logins a restarted server forgot.
func (rt *Router) RestoreRedisUsers(ctx context.Context) {
	st, ok := rt.dbAccess.(dbaccess.RedisStore)
	if !ok || rt.execRuntime == nil || rt.databases == nil {
		return
	}
	rows, err := st.ListDatabaseRedisACLs(ctx, "")
	if err != nil {
		rt.logger.Warn("api: restore redis logins: list failed", slog.String("error", err.Error()))
		return
	}
	seen := map[string]bool{}
	for _, row := range rows {
		if seen[row.Database] {
			continue
		}
		seen[row.Database] = true
		if err := rt.restoreRedisUsersOf(ctx, row.Database); err != nil {
			rt.logger.Debug("api: restore redis logins skipped", slog.String("database", row.Database), slog.String("error", err.Error()))
		}
	}
}

func (rt *Router) restoreRedisUsersOf(ctx context.Context, name string) error {
	desired, err := rt.databases.GetDesiredDatabase(ctx, name)
	if err != nil {
		return err
	}
	nodeRuntime, err := rt.execRuntime(desired.NodeID)
	if err != nil {
		return err
	}
	inspectCtx, cancel := context.WithTimeout(ctx, dockerInspectTimeout)
	defer cancel()
	state, err := nodeRuntime.InspectByName(inspectCtx, databaseContainerName(name))
	if err != nil || state == nil || !state.Running {
		return err
	}
	users, ok := rt.databaseUserManager(desired, nodeRuntime, state.ID)
	redis, isRedis := users.(dbaccess.Redis)
	if !ok || !isRedis {
		return nil
	}
	n, err := redis.Restore(ctx)
	if n > 0 {
		rt.logger.Info("api: redis logins restored after a restart", slog.String("database", name), slog.Int("count", n))
	}
	return err
}
