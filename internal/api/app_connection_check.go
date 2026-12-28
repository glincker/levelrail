package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/extdb"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/store"
)

// Verdicts of a connection check: each names the thing to fix.
const (
	connCheckOK       = "ok"
	connCheckDNS      = "dns"
	connCheckNetwork  = "network"
	connCheckPassword = "password"
	connCheckTLS      = "tls"
	connCheckUnknown  = "unknown"
)

type appConnectionCheck struct {
	EnvVar    string `json:"env_var"`
	Database  string `json:"database_name"`
	Result    string `json:"result"`
	Detail    string `json:"detail,omitempty"`
	Host      string `json:"host,omitempty"`
	Port      int    `json:"port,omitempty"`
	LatencyMs int    `json:"latency_ms"`
}

var dnsFailureRe = lazyre.New(`(?i)could not translate host name|no such host|name or service not known|temporary failure in name resolution|getaddrinfo|enotfound|unknown (mysql server )?host|could not resolve`)

func connCheckVerdict(res extdb.Result) string {
	// ref: 4f4c962bd759
	switch res.Status {
	case extdb.StatusReachable, extdb.StatusSlow:
		return connCheckOK
	case extdb.StatusAuthFailed:
		return connCheckPassword
	case extdb.StatusTLSError:
		return connCheckTLS
	case extdb.StatusUnreachable:
		if dnsFailureRe.MatchString(res.Reason) {
			return connCheckDNS
		}
		return connCheckNetwork
	}
	return connCheckUnknown
}

// connCheckEngine maps a managed engine onto the client the probe can run.
func connCheckEngine(engine string) (string, bool) {
	switch engine {
	case store.EnginePostgres:
		return extdb.EnginePostgres, true
	case store.EngineMySQL:
		return extdb.EngineMySQL, true
	case store.EngineMariaDB:
		return extdb.EngineMariaDB, true
	case store.EngineMongoDB:
		return extdb.EngineMongoDB, true
	case store.EngineRedis, store.EngineKeyDB, store.EngineValkey, store.EngineDragonfly:
		return extdb.EngineRedis, true
	}
	return "", false
}

// handleCheckAppConnection tests one database connection by logging in from a
// helper on the app's own network.
func (rt *Router) handleCheckAppConnection(w http.ResponseWriter, r *http.Request) {
	ctx, name, envVar := r.Context(), r.PathValue("name"), r.PathValue("env_var")
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: check connection: load app failed", err, slog.String("name", name))
		return
	}
	ref, ok := svc.DatabaseEnv[envVar]
	if att := svc.DatabaseAttachment; !ok && att != nil && att.EnvVar == envVar {
		ref, ok = store.DatabaseEnvRef{Database: att.DatabaseName, Field: att.Field}, true
	}
	if !ok {
		writeError(w, http.StatusNotFound, "this app has no database connection under that variable")
		return
	}
	if !rt.authorizeDatabaseRefs(w, r, name, ref.Database) {
		return
	}
	d, external, err := rt.lookupAppDatabase(ctx, ref.Database)
	if errors.Is(err, store.ErrDatabaseNotFound) {
		writeError(w, http.StatusConflict, "the connected database no longer exists")
		return
	} else if err != nil {
		rt.internalError(w, "api: check connection: look up database failed", err, slog.String("database", ref.Database))
		return
	}
	out := appConnectionCheck{EnvVar: envVar, Database: ref.Database, Result: connCheckUnknown}
	var conn extdb.Conn
	if external {
		rec, err := rt.externalDatabases.GetExternalDatabase(ctx, ref.Database)
		if err != nil {
			rt.internalError(w, "api: check connection: load external database failed", err, slog.String("database", ref.Database))
			return
		}
		var pw extdb.PasswordSource
		if rt.secrets != nil {
			pw = rt.secrets
		}
		if conn, err = extdb.ConnFromRecord(ctx, *rec, pw); err != nil {
			rt.internalError(w, "api: check connection: load connection failed", err, slog.String("database", ref.Database))
			return
		}
	} else {
		engine, supported := connCheckEngine(d.Engine)
		if !supported {
			writeError(w, http.StatusBadRequest, "testing a connection is not supported for "+d.Engine+" databases")
			return
		}
		if !application.SameNode(svc.NodeID, d.NodeID, rt.localNodeID) {
			out.Detail = "the app and the database run on different servers, which this test cannot follow yet"
			writeJSON(w, http.StatusOK, out)
			return
		}
		if conn, err = rt.managedCheckConn(ctx, d, ref); err != nil {
			rt.internalError(w, "api: check connection: load credentials failed", err, slog.String("database", ref.Database))
			return
		}
		conn.Engine = engine
		appID := svc.AppID
		if appID == "" {
			appID = svc.Name
		}
		conn.Network = application.NetworkName(rt.brand.ShortName, appID)
	}
	release, ok := rt.acquireExternalProbe(r)
	if !ok {
		writeProbeBusy(w)
		return
	}
	defer release()
	res, err := rt.externalProbe(ctx, ref.Database, svc.NodeID, conn)
	if err != nil {
		writeError(w, http.StatusBadGateway, "the app's server cannot be reached to run the test")
		return
	}
	out.Result, out.Detail, out.Host, out.Port, out.LatencyMs = connCheckVerdict(res), res.Reason, conn.Host, conn.Port, res.LatencyMs
	writeJSON(w, http.StatusOK, out)
}

// managedCheckConn builds the login a same-node app resolves at deploy time.
func (rt *Router) managedCheckConn(ctx context.Context, d *store.DesiredDatabase, ref store.DatabaseEnvRef) (extdb.Conn, error) {
	if rt.secrets == nil {
		return extdb.Conn{}, errors.New("secrets are not configured")
	}
	port, _ := database.ContainerPort(d.Engine)
	c := extdb.Conn{Host: database.ContainerName(d.Name), Port: port, User: d.Name, Database: d.Name}
	key, hasKey := database.PasswordSecretKey(d.Engine)
	if database.SupportsRedisPassword(d.Engine) {
		c.User, c.Database = "", ""
		key = database.RedisPasswordEnvKey
		exists, err := rt.secrets.Exists(ctx, d.Name, key)
		if err != nil {
			return c, err
		}
		hasKey = exists
	}
	if ref.Login != "" {
		c.User, key, hasKey = ref.Login, store.LinkRolePasswordKey(ref.Login), true
	}
	if hasKey {
		pw, err := rt.secrets.Resolve(ctx, d.Name, key)
		if err != nil {
			return c, err
		}
		c.Password = pw
	}
	if database.PoolerActive(d) {
		c.Port = database.PoolerPort
		return c, nil
	}
	if database.SupportsTLS(d.Engine) {
		tls, err := rt.secrets.Exists(ctx, d.Name, database.TLSCertEnvKey)
		if err != nil {
			return c, err
		}
		modes, ok := rt.databases.(interface {
			GetDatabaseTLSMode(ctx context.Context, database string) (string, error)
		})
		optional := false
		if tls && ok {
			mode, merr := modes.GetDatabaseTLSMode(ctx, d.Name)
			optional = merr == nil && mode == store.DatabaseTLSModeOptional
		}
		if tlsPort, has := database.TLSContainerPort(d.Engine); tls && !optional && has {
			c.TLSMode = "require"
			if tlsPort != 0 {
				c.Port = tlsPort
			}
		}
	}
	return c, nil
}
