// Package database implements the managed database controller:
package database

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/bindaddr"
	"github.com/glincker/levelrail/internal/dbprovision"
	"github.com/glincker/levelrail/internal/dbviewer"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

// Data paths inside the container each engine's image expects its
// volume mounted at.
const (
	redisDataPath      = "/data"
	postgresDataPath   = "/var/lib/postgresql/data"
	mysqlDataPath      = "/var/lib/mysql"
	mongoDataPath      = "/data/db"
	documentdbDataPath = "/data"
	clickhouseDataPath = "/var/lib/clickhouse"
)

// Container ports each engine's image listens on, used to publish the
// right port when a database's desired state has PubliclyAccessible set
// (store.DesiredDatabase, migrations/0026_database_public_access.sql).
// This is real per-engine behavior, not data, so it lives here rather
// than in database_engines.yaml, the same "identity/display metadata
// only" boundary that registry's own doc comment already draws.
const (
	redisContainerPort    = 6379
	postgresContainerPort = 5432
	mysqlContainerPort    = 3306
	mongoContainerPort    = 27017
	// documentdbContainerPort is the image gateway port, kept off 27017 by upstream default.
	documentdbContainerPort = 10260
	clickhouseContainerPort = 8123
	// redisTLSContainerPort is Redis's own --tls-port value this
	// controller sets when TLS is enabled (WithTLS): --port 0 disables
	// the plaintext port entirely, so this becomes the only port a
	// Redis-family container with TLS actually listens on.
	redisTLSContainerPort = 6380
)

const defaultStopTimeout = 10 * time.Second

// postgresWALArchivePath is where this controller mounts a PITR-enabled
// Postgres database's own wal-archive volume (walArchiveVolumeName):
// archive_command below copies each completed WAL segment here as it's
// produced, and a PITR restore's own restore_command (internal/backup's
// ContainerPITRRestorer) reads segments back from this identical path,
// since a restore reuses this same container's own volumes rather than
// requiring a separate WAL-shipping destination. See PITRRestorer's own
// doc comment for the full restore sequence this path is one half of.
const postgresWALArchivePath = "/var/lib/postgresql/wal_archive"

// pitrLabelKey is a Docker label reconcileEngine sets on every database
// container reflecting whether store.DesiredDatabase.PITREnabled was
// true at create/replace time. reconcileEngine's own diff logic (see its
// "case state.Image != image" and its PITR-label sibling below) has no
// way to compare a running container's actual command/env against
// desired state's built spec.Command/spec.Env, only its image and
// published ports (docker.ContainerState carries neither); a label is
// the one piece of a running container's create-time configuration this
// controller can both set and later observe via InspectByName, so
// toggling PITREnabled is detectable and triggers the same sequential
// replaceContainer path an image change already does.
const pitrLabelKey = "levelrail.pitr-enabled"

// tlsCertLabelKey marks a container whose served certificate is the ECDSA
// one. A TLS container without it carries a legacy ed25519 certificate that
// libpq rejects, so the controller rewrites the certs volume and replaces it.
const (
	tlsCertLabelKey   = "levelrail.tls-cert"
	tlsCertLabelValue = "ecdsa-p256"
)

func pitrLabelValue(enabled bool) string {
	if enabled {
		return "true"
	}
	return "false"
}

// portTaken reports a start refused because the host port is in use.
func portTaken(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "port is already allocated") || strings.Contains(msg, "address already in use")
}

// publicBindLabelKey records the public host binding a container was created with.
const publicBindLabelKey = "levelrail.db.public-bind"

// pitrEnabledFromLabel reads pitrLabelKey back off an observed
// container's labels, treating an absent key as false rather than as a
// mismatch to correct: every database container created before this
// feature existed has no such label at all, and none of them ever had
// PITR active, so "absent" and "false" must compare equal or this
// controller would replace every already-running database container,
// PITR-unrelated or not, the very first time it reconciles one under a
// build that includes this feature (proven by this package's own
// existing AlreadyRunning/RestartAfterCrash tests, which seed a running
// container's observed state with no labels at all and require a
// no-op).
func pitrEnabledFromLabel(labels map[string]string) bool {
	return labels[pitrLabelKey] == "true"
}

// defaultSlowQueryThresholdMs is the slow-query-log duration threshold
// applied when no WithSlowQueryThreshold option is configured: any
// Postgres or MySQL statement taking at least this long is captured in
// the container's own log stream, which
// internal/api/database_slow_queries.go later parses back out
// (internal/slowquery). 1000ms is a conventional slow-query default
// (MySQL's own long_query_time default is 10s, but 1s surfaces enough to
// be useful without logging every ordinary query on a busy database).
const defaultSlowQueryThresholdMs = 1000

// Store is the narrow surface this controller needs from
// internal/store, so tests can fake it without a real database. *store.DB
// satisfies this.
type Store interface {
	GetDesiredDatabase(ctx context.Context, name string) (*store.DesiredDatabase, error)
}

// PostgresCredentials is what Postgres reconciliation needs once
// envelope-encrypted secrets land: a username and
// password to inject as POSTGRES_USER/POSTGRES_PASSWORD. Deliberately a
// plain struct, not wired to any secret store: Controller takes an
// optional, currently-always-nil *PostgresCredentials so real Postgres
// support turns on by populating it, not by rewriting this controller.
type PostgresCredentials struct {
	Username string
	Password string
}

// MySQLCredentials is what MySQL reconciliation needs: the same
// dbName-scoped username/password shape PostgresCredentials already
// establishes, injected as MYSQL_USER/MYSQL_PASSWORD/MYSQL_DATABASE
// (see reconcileMySQLEnv). Password also backs MYSQL_ROOT_PASSWORD:
// unlike Postgres' image, MySQL's own image refuses to start at all
// without a root password (or an explicit, deliberately-not-used
// empty-password opt-out), so there is no unauthenticated-but-running
// MySQL state this controller could otherwise reach.
type MySQLCredentials struct {
	Username string
	Password string
}

// MongoDBCredentials is what MongoDB reconciliation needs: the same
// dbName-scoped username/password shape PostgresCredentials/
// MySQLCredentials already establish, injected as
// MONGO_INITDB_ROOT_USERNAME/MONGO_INITDB_ROOT_PASSWORD, the official
// mongo image's own root-credential env vars. Unlike MySQL's image,
// mongo's does not refuse to start without these, so this controller
// still requires them (WithMongoDBCredentials unset blocks reconciling
// just like an unset WithPostgresCredentials/WithMySQLCredentials
// does), keeping every managed database on the same "never
// unauthenticated" posture rather than making Mongo the one exception.
type MongoDBCredentials struct {
	Username string
	Password string
}

// MariaDBCredentials is MySQLCredentials' counterpart for the official
// mariadb image. Injected as MARIADB_ROOT_PASSWORD/MARIADB_USER/
// MARIADB_PASSWORD/MARIADB_DATABASE, not the MYSQL_* names: the mariadb
// image accepts MYSQL_* only as a legacy alias ("MARIADB_* variables
// will be used in preference to MYSQL_* variables" per its own docs),
// and from MariaDB 11 the mysqldump/mysql client binaries themselves are
// gone from the image, so this controller and internal/backup's dump/
// restore commands both use the MariaDB-native names throughout, not the
// MySQL-shaped ones this image only keeps for someone else's old scripts.
type MariaDBCredentials struct {
	Username string
	Password string
}

// ClickHouseCredentials is what ClickHouse reconciliation needs,
// injected as CLICKHOUSE_USER/CLICKHOUSE_PASSWORD/CLICKHOUSE_DB. Unlike
// MySQL/MariaDB, the image doesn't refuse to start without these, but
// this controller still requires them, the same "never unauthenticated"
// posture MongoDBCredentials' own doc comment explains.
type ClickHouseCredentials struct {
	Username string
	Password string
}

// PostgresNeedsPGDATA reports whether a Postgres image tag is major 18 or
// newer, whose default PGDATA moved under /var/lib/postgresql/<major>/: without
// pinning it back, the data directory falls outside the mounted volume and a
// container recreate loses the data. Older images keep the unchanged env.
func PostgresNeedsPGDATA(version string) bool {
	end := 0
	for end < len(version) && version[end] >= '0' && version[end] <= '9' {
		end++
	}
	major, err := strconv.Atoi(version[:end])
	return err == nil && major >= 18
}

// ClickHouseIdent maps a database name to a ClickHouse identifier the image
// entrypoint can use: it interpolates CLICKHOUSE_DB and CLICKHOUSE_USER into
// unquoted SQL, so a hyphen fails the CREATE and leaves no database.
func ClickHouseIdent(name string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || r == '.' {
			return '_'
		}
		return r
	}, name)
}

// Controller converges one named database's desired state (read fresh
// from Store on every Reconcile, never cached) to a running,
// volume-backed container.
type Controller struct {
	chownTimeout    func() time.Duration
	dbName          string
	homeNode        *string // nil means unchecked, see WithHomeNode
	store           Store
	runtime         docker.Runtime
	postgresCreds   *PostgresCredentials
	mysqlCreds      *MySQLCredentials
	mongoCreds      *MongoDBCredentials
	mariadbCreds    *MariaDBCredentials
	clickhouseCreds *ClickHouseCredentials
	// clickhouseExplorerPassword is empty until the read-only login can be kept.
	clickhouseExplorerPassword string
	clickhouseExplorerSettings func(context.Context) (dbviewer.Limits, time.Duration)
	apiKeyCreds                *APIKeyCredentials
	tls                        *TLSMaterial
	tlsDisabled                bool
	tlsOptional                bool
	redisBlocked               bool
	redisCreds                 *RedisCredentials
	meshDNSFn                  func() []string // live pick, wins over meshDNSAddr, see WithMeshDNSFunc
	meshDNSAddr                string          // empty is valid: no mesh DNS server is running, or it hasn't resolved a container-reachable address, see WithMeshDNSAddr
	meshEndpoints              meshEndpointResolver
	meshPorts                  MeshPortLookup
	// slowQueryThresholdMs is 0 (the default) whenever WithSlowQueryThreshold
	// isn't set, meaning "use defaultSlowQueryThresholdMs"; see
	// effectiveSlowQueryThresholdMs.
	slowQueryThresholdMs int
	nodeCPULimit         func(nodeID string) docker.CPULimitSupport
	paramsMaxMemoryMB    func() int
	crashLoopLive        func() (int, time.Duration)
	provRec              *dbprovision.Recorder
	prov                 *dbprovision.Tracker
	probe                func(ctx context.Context, addr string) error
	agentVersion         AgentVersionLookup
	now                  func() time.Time
	// shared holds the params watch and recreate guard across the per pass
	// controller rebuild; New gives a private one when none is wired.
	shared *SharedState
	// remoteNode means the control plane cannot dial the container address.
	remoteNode bool
	// restartPolicy reads the live containers.restart_policy setting.
	restartPolicy func(context.Context) string
	// fence is set per pass for a database with copies, nil for every other one.
	fence *store.DatabaseFence
}

// Option configures optional Controller behavior.
type Option func(*Controller)

// WithPostgresCredentials supplies the credentials Postgres reconciliation
// needs. Until envelope-encrypted secrets exist nothing calls this, so
// every Postgres database reports the credentials-blocked condition instead of starting
// an unauthenticated container.
func WithPostgresCredentials(creds *PostgresCredentials) Option {
	return func(c *Controller) { c.postgresCreds = creds }
}

// WithMySQLCredentials supplies the credentials MySQL reconciliation
// needs, the same "populate to activate, no restructuring needed"
// shape WithPostgresCredentials already establishes. Without one, every
// MySQL database reports the credentials-blocked condition, identical
// reasoning to Postgres: no container starts without real auth.
func WithMySQLCredentials(creds *MySQLCredentials) Option {
	return func(c *Controller) { c.mysqlCreds = creds }
}

// WithMongoDBCredentials supplies the credentials MongoDB reconciliation
// needs, the same "populate to activate, no restructuring needed" shape
// WithPostgresCredentials/WithMySQLCredentials already establish.
// Without one, every MongoDB database reports the credentials-blocked
// condition, identical reasoning to Postgres and MySQL.
func WithMongoDBCredentials(creds *MongoDBCredentials) Option {
	return func(c *Controller) { c.mongoCreds = creds }
}

// WithMariaDBCredentials supplies the credentials MariaDB reconciliation
// needs, the same "populate to activate, no restructuring needed" shape
// the other WithXCredentials options already establish. Without one,
// every MariaDB database reports the credentials-blocked condition.
func WithMariaDBCredentials(creds *MariaDBCredentials) Option {
	return func(c *Controller) { c.mariadbCreds = creds }
}

// WithClickHouseCredentials supplies the credentials ClickHouse
// reconciliation needs. Without one, every ClickHouse database reports
// the credentials-blocked condition.
func WithClickHouseCredentials(creds *ClickHouseCredentials) Option {
	return func(c *Controller) { c.clickhouseCreds = creds }
}

// WithTLS supplies the self-signed certificate/key an engine that
// SupportsTLS should terminate TLS with, generated once and persisted
// the same way credentials already are (cmd/levelrail's tlsMaterialFor).
// Read only for engines ServerTLSEngine reports; every other engine
// ignores it. Nil (the default) reconciles exactly as before this
// option existed: plaintext, same as every database created before this
// feature.
func WithTLS(material *TLSMaterial) Option {
	return func(c *Controller) { c.tls = material }
}

// WithTLSDisabled marks TLS as deliberately off so a container still serving TLS is replaced; a nil WithTLS alone never downgrades.
func WithTLSDisabled() Option {
	return func(c *Controller) { c.tlsDisabled = true }
}

// WithMeshDNSAddr points every container this controller creates at addr,
// a bare nameserver IP (never "ip:port": neither Docker's DNS HostConfig
// field nor a container's own resolv.conf supports a non-standard
// nameserver port, confirmed live while building this option, see
// cmd/levelrail/mesh.go's dockerNameserverPort doc comment), as an
// additional nameserver ahead of whatever Docker's own resolver would
// otherwise configure (docker.ContainerSpec.DNS). Without one configured
// (the default, empty string), Reconcile behaves exactly as before this
// field existed: no DNS override at all. addr is expected to already be a
// real, container-reachable address (cmd/levelrail/mesh.go's
// containerDNSAddr resolves Docker's own bridge gateway IP, only once the
// mesh DNS server is confirmed bound to port 53); this controller does
// not validate it.
func WithMeshDNSAddr(addr string) Option {
	return func(c *Controller) { c.meshDNSAddr = addr }
}

// WithMeshDNSFunc picks the container DNS servers at create time, so a gateway listener that comes up later is used.
func WithMeshDNSFunc(fn func() []string) Option {
	return func(c *Controller) { c.meshDNSFn = fn }
}

// WithSlowQueryThreshold sets the Postgres log_min_duration_statement/
// MySQL long_query_time threshold, in milliseconds, above which a
// statement is captured in the container's own log stream. ms <= 0
// leaves the field unset, so Reconcile falls back to
// defaultSlowQueryThresholdMs; this mirrors every other WithX option's
// "unset means the documented default" shape rather than requiring every
// caller to know the default value itself. Only read by the Postgres and
// MySQL cases in Reconcile.
func WithSlowQueryThreshold(ms int) Option {
	return func(c *Controller) {
		if ms > 0 {
			c.slowQueryThresholdMs = ms
		}
	}
}

// effectiveSlowQueryThresholdMs returns the configured threshold, or
// defaultSlowQueryThresholdMs when none was set.
func (c *Controller) effectiveSlowQueryThresholdMs() int {
	if c.slowQueryThresholdMs > 0 {
		return c.slowQueryThresholdMs
	}
	return defaultSlowQueryThresholdMs
}

// New builds a Controller for dbName.
func New(dbName string, dbStore Store, runtime docker.Runtime, opts ...Option) *Controller {
	ctrl := &Controller{
		dbName:  dbName,
		store:   dbStore,
		runtime: runtime,
	}
	for _, opt := range opts {
		opt(ctrl)
	}
	if ctrl.shared == nil {
		ctrl.shared = NewSharedState()
	}
	return ctrl
}

// WithRemoteNode marks a database on a remote agent node, where no ready
// probe can reach the container, so no params watch is started.
func WithRemoteNode(remote bool) Option {
	return func(c *Controller) { c.remoteNode = remote }
}

// Name implements reconcile.Controller.
func (c *Controller) Name() string { return ControllerName(c.dbName) }

// ControllerName is Name's naming convention, usable without a *Controller.
func ControllerName(dbName string) string { return "database/" + dbName }

// WithProvisionRecorder makes the controller report each creation step to rec.
func WithProvisionRecorder(rec *dbprovision.Recorder) Option {
	return func(c *Controller) { c.provRec = rec }
}

// Reconcile implements reconcile.Controller.
func (c *Controller) Reconcile(ctx context.Context) (reconcile.Result, error) {
	if c.provRec == nil {
		res, err := c.reconcileOnce(ctx)
		return c.noteCPUWeight(ctx, c.rollbackFailedParams(ctx, res)), err
	}
	c.prov = c.provRec.Open(ctx, c.dbName)
	defer func() { c.prov = nil }()
	res, err := c.reconcileOnce(ctx)
	c.finishProvision(ctx, res, err)
	res = c.noteCPUWeight(ctx, c.rollbackFailedParams(ctx, res))
	return res, err
}

func (c *Controller) finishProvision(ctx context.Context, res reconcile.Result, err error) {
	if c.prov == nil || len(res.Conditions) == 0 {
		return
	}
	cond := res.Conditions[0]
	switch cond.Status {
	case reconcile.ConditionTrue:
		c.prov.Finish()
	case reconcile.ConditionFalse:
		msg := cond.Message
		if msg == "" && err != nil {
			msg = err.Error()
		}
		if msg == "" {
			msg = cond.Reason
		}
		if step := dbprovision.FailStepForReason(cond.Reason, c.prov.PullFinished(), msg); step != "" {
			if crashLoopReasons(cond.Reason) {
				c.captureCrash(ctx)
			}
			c.prov.Fail(step, errors.New(msg))
		}
	}
}

func (c *Controller) reconcilePlaced(ctx context.Context) (reconcile.Result, error) {
	desired, err := c.store.GetDesiredDatabase(ctx, c.dbName)
	if errors.Is(err, store.ErrDatabaseNotFound) {
		// Not a failure: a controller can be registered for a database
		// before its first save has ever written desired state.
		return unknownResult("NoDesiredState"), nil
	}
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("database/%s: get desired database: %w", c.dbName, err)
	}
	if c.builtForOtherHome(desired) {
		return reconcile.Result{}, errPlacedElsewhere
	}

	// Suspended is an operator-requested stop (DesiredDatabase.Suspended's
	// own doc comment): converge to zero containers and return early, via
	// the same Teardown every other full-lifecycle caller of this
	// controller already uses. The data volume is untouched, so resuming
	// later recreates a fresh container against the same data.
	if desired.Suspended {
		if err := c.Teardown(ctx); err != nil {
			return notReady("SuspendFailed", err), fmt.Errorf("database/%s: suspend: %w", c.dbName, err)
		}
		return unknownResult("Suspended"), nil
	}

	if c.redisBlocked && SupportsRedisPassword(desired.Engine) {
		return credentialsBlockedResult(), nil
	}

	if desired.PubliclyAccessible && RefusesPublicBind(desired.Engine, c.redisPassword() != "", desired.PublicBindAddress) {
		err := fmt.Errorf("%s has no password, so it is only published on the host's loopback address", desired.Engine)
		return notReady("UnauthenticatedExposureRefused", err), nil
	}

	switch desired.Engine {
	case store.EngineRedis:
		command, containerPort := redisServerArgs(c.tls, c.tlsOptional, c.redisPassword(), redisServerBin)
		return c.reconcileEngine(ctx, desired, nil, command, redisDataPath, containerPort, c.tls, c.engineParamsSpec(desired), c.redisAccess())

	case store.EnginePostgres:
		if c.postgresCreds == nil {
			// Deliberately not an error: this is a known, permanent,
			// documented block until envelope-encrypted secrets land, not
			// a transient failure that should retry-and-log-error forever. The
			// condition itself is the loud explanation.
			return credentialsBlockedResult(), nil
		}
		env := map[string]string{
			"POSTGRES_USER":     c.postgresCreds.Username,
			"POSTGRES_PASSWORD": c.postgresCreds.Password,
		}
		if PostgresNeedsPGDATA(desired.Version) {
			env["PGDATA"] = postgresDataPath
		}
		command := postgresCommand(c.tls, c.effectiveSlowQueryThresholdMs(), desired.PITREnabled)
		res, err := c.reconcileEngine(ctx, desired, env, command, postgresDataPath, postgresContainerPort, c.tls, c.engineParamsSpec(desired))
		if err != nil {
			return res, err
		}
		return c.withPooler(ctx, desired, res), nil

	case store.EngineMySQL:
		if c.mysqlCreds == nil {
			// Same reasoning as the Postgres branch above: a known,
			// permanent, documented block, not a transient failure.
			return credentialsBlockedResult(), nil
		}
		env := map[string]string{
			// MYSQL_ROOT_PASSWORD is mandatory for this image to start
			// at all (see MySQLCredentials' own doc comment); MYSQL_USER/
			// MYSQL_PASSWORD/MYSQL_DATABASE mirror the dbName-scoped
			// user+database Postgres' own POSTGRES_USER already creates,
			// so both engines end up with an equivalent "one user, one
			// database, named after the resource" shape from this
			// controller's point of view.
			"MYSQL_ROOT_PASSWORD": c.mysqlCreds.Password,
			"MYSQL_DATABASE":      c.dbName,
			"MYSQL_USER":          c.mysqlCreds.Username,
			"MYSQL_PASSWORD":      c.mysqlCreds.Password,
		}
		command := mysqlCommand(c.effectiveSlowQueryThresholdMs(), c.tls, desired.PITREnabled)
		return c.reconcileEngine(ctx, desired, env, command, mysqlDataPath, mysqlContainerPort, c.tls, c.engineParamsSpec(desired))

	case store.EngineMongoDB:
		if c.mongoCreds == nil {
			// Same reasoning as the Postgres/MySQL branches above: a
			// known, permanent, documented block, not a transient failure.
			return credentialsBlockedResult(), nil
		}
		env := map[string]string{
			"MONGO_INITDB_ROOT_USERNAME": c.mongoCreds.Username,
			"MONGO_INITDB_ROOT_PASSWORD": c.mongoCreds.Password,
		}
		command := mongoCommand(c.tls)
		if desired.OplogTargetID != "" {
			command = mongoOplogCommand(containerName(c.dbName), command)
		}
		return c.reconcileEngine(ctx, desired, env, command, mongoDataPath, mongoContainerPort, c.tls, c.engineParamsSpec(desired))

	case store.EngineDocumentDB:
		return c.reconcileDocumentDB(ctx, desired)

	case store.EngineMariaDB:
		if c.mariadbCreds == nil {
			// Same reasoning as the Postgres/MySQL/MongoDB branches above:
			// a known, permanent, documented block, not a transient
			// failure.
			return credentialsBlockedResult(), nil
		}
		env := map[string]string{
			// See MariaDBCredentials' own doc comment for why these are
			// MARIADB_*, not MYSQL_*: the same one-user-one-database shape
			// the EngineMySQL case above sets up, MariaDB-native names.
			"MARIADB_ROOT_PASSWORD": c.mariadbCreds.Password,
			"MARIADB_DATABASE":      c.dbName,
			"MARIADB_USER":          c.mariadbCreds.Username,
			"MARIADB_PASSWORD":      c.mariadbCreds.Password,
		}
		// Same data path/port/slow-query flags as mysql, MariaDB is a compatible fork.
		command := mysqlCommand(c.effectiveSlowQueryThresholdMs(), c.tls, desired.PITREnabled)
		return c.reconcileEngine(ctx, desired, env, command, mysqlDataPath, mysqlContainerPort, c.tls, c.engineParamsSpec(desired))

	case store.EngineKeyDB:
		// KeyDB is a Redis-protocol-compatible drop-in fork: same
		// passwordless-by-default posture, same /data path, same port,
		// reused directly rather than duplicating identical constants
		// under a new name. See the package doc comment for why an
		// unauthenticated Redis-family database is an accepted posture
		// here.
		command, containerPort := redisServerArgs(c.tls, c.tlsOptional, c.redisPassword(), keydbServerBin)
		return c.reconcileEngine(ctx, desired, nil, command, redisDataPath, containerPort, c.tls, c.redisAccess())

	case store.EngineValkey:
		// Same /data path, port and defaults as Redis and the same TLS flags,
		// but the TLS command must name the binary the Valkey image ships.
		command, containerPort := redisServerArgs(c.tls, c.tlsOptional, c.redisPassword(), valkeyServerBin)
		return c.reconcileEngine(ctx, desired, nil, command, redisDataPath, containerPort, c.tls, c.engineParamsSpec(desired), c.redisAccess())

	case store.EngineDragonfly:
		// dragonflyCommand pins dbfilename so restoreRedisLike's
		// /data/dump.rdb write actually gets loaded on restart; Dragonfly's
		// own default (dump-{timestamp}) never matches that path.
		if c.tls != nil && c.redisPassword() == "" {
			return notReady("TLSNeedsPassword", errors.New("dragonfly refuses TLS without a password")), nil
		}
		return c.reconcileEngine(ctx, desired, nil, dragonflyCommand(os.Getenv(EnvDragonflyProactorThreads), c.tls), redisDataPath, redisContainerPort, c.tls, dragonflyAccess(c.redisPassword()))

	case store.EngineClickHouse:
		if c.clickhouseCreds == nil {
			return credentialsBlockedResult(), nil
		}
		env := map[string]string{
			"CLICKHOUSE_DB":                        ClickHouseIdent(c.dbName),
			"CLICKHOUSE_USER":                      ClickHouseIdent(c.clickhouseCreds.Username),
			"CLICKHOUSE_PASSWORD":                  c.clickhouseCreds.Password,
			"CLICKHOUSE_DEFAULT_ACCESS_MANAGEMENT": "1",
		}
		command, containerPort := clickhouseServer(c.tls)
		res, err := c.reconcileEngine(ctx, desired, env, command, clickhouseDataPath, containerPort, c.tls)
		if err == nil {
			c.ensureClickHouseExplorer(ctx, res)
		}
		return res, err

	case store.EngineMeilisearch, store.EngineQdrant, store.EngineTypesense:
		return c.reconcileSearchEngine(ctx, desired)

	case store.EngineNATS:
		return c.reconcileNATS(ctx, desired)

	case store.EngineRabbitMQ:
		return c.reconcileRabbitMQ(ctx, desired)

	case store.EngineDynamoDB:
		if desired.PubliclyAccessible && desired.PublicBindAddress != "" && desired.PublicBindAddress != bindaddr.Private {
			err := errors.New("dynamodb has no authentication, so it is only published on the host's loopback address")
			return notReady("UnauthenticatedExposureRefused", err), nil
		}
		if res, stop := c.prepareDynamoDBVolume(ctx); stop {
			return res, nil
		}
		return c.reconcileEngine(ctx, desired, nil, dynamoDBCommand(desired.Resources), dynamoDBDataPath, dynamoDBContainerPort, nil, dynamoDBSpec())

	case store.EngineMemcached:
		if desired.PubliclyAccessible && desired.PublicBindAddress != "" && desired.PublicBindAddress != bindaddr.Private {
			err := errors.New("memcached has no authentication, so it is only published on the host's loopback address")
			return notReady("UnauthenticatedExposureRefused", err), nil
		}
		return c.reconcileEngine(ctx, desired, nil, nil, "", memcachedContainerPort, nil, memcachedSpec(desired.Resources))

	default:
		err := fmt.Errorf("unrecognized engine %q", desired.Engine)
		return notReady("UnknownEngine", err), fmt.Errorf("database/%s: %w", c.dbName, err)
	}
}

// Teardown stops and removes this database's container, if one exists.
// Used both by a caller that owns this database's full lifecycle (an
// ephemeral preview database, internal/api/preview_environments_databases.go)
// and by callers that must call it themselves right after moving or
// deleting desired state: Reconcile treats ErrDatabaseNotFound as "not
// deployed yet," not "stop everything," so a moved-off-this-node or
// deleted database is never reconciled here again otherwise. Idempotent
// and safe to call again after a partial failure: InspectByName reports
// the container's real state fresh on every call, so a Stop that already
// ran (or a Remove that already succeeded) is simply skipped rather than
// retried into an error. Does not remove the container's data volume;
// see dataVolumeName's own doc comment.
func (c *Controller) Teardown(ctx context.Context) error {
	if err := c.RemoveContainer(ctx); err != nil {
		return err
	}
	// A foreign container on the network must not block deleting the database.
	if err := c.runtime.RemoveNetwork(ctx, PrivateNetworkName(c.dbName)); err != nil && !errors.Is(err, docker.ErrNetworkInUse) {
		return fmt.Errorf("database/%s: remove private network: %w", c.dbName, err)
	}
	return c.removeCertsHelpers(ctx)
}

// RemoveContainer stops and removes the container and its pooler. Volumes and
// the network stay, so the next reconcile pass rebuilds it on the same data.
func (c *Controller) RemoveContainer(ctx context.Context) error {
	c.shared.clearWatch(c.dbName)
	// The pooler shares the database's namespace, so it goes first.
	if err := c.removePooler(ctx); err != nil {
		return err
	}
	target := containerName(c.dbName)
	state, err := c.runtime.InspectByName(ctx, target)
	if err != nil {
		return fmt.Errorf("database/%s: inspect %q: %w", c.dbName, target, err)
	}
	if state != nil {
		if state.Running {
			if err := c.runtime.Stop(ctx, state.ID, defaultStopTimeout); err != nil {
				return fmt.Errorf("database/%s: stop %q: %w", c.dbName, target, err)
			}
		}
		if err := c.runtime.Remove(ctx, state.ID, true); err != nil {
			return fmt.Errorf("database/%s: remove %q: %w", c.dbName, target, err)
		}
	}
	return nil
}

// removeCertsHelpers drops certs helper containers a dropped connection or crash left behind.
func (c *Controller) removeCertsHelpers(ctx context.Context) error {
	helpers, err := c.runtime.ListByPrefix(ctx, "dbcerts-")
	if err != nil {
		return fmt.Errorf("database/%s: list certs helpers: %w", c.dbName, err)
	}
	for _, h := range helpers {
		if h.Labels[certsHelperLabelKey] != certsVolumeName(c.dbName) {
			continue
		}
		if err := c.runtime.Remove(ctx, h.ID, true); err != nil {
			return fmt.Errorf("database/%s: remove certs helper %q: %w", c.dbName, h.Name, err)
		}
	}
	return nil
}

// reconcileEngine is the real convergence logic, shared by every engine
// this controller reconciles. It ensures the database's data volume
// exists, then ensures the right container exists and is running.
// tlsMaterial is non-nil only for an engine WithTLS was configured for
// and that SupportsTLS (Postgres, Redis today): reconcileEngine mounts
// it read-only at certsMountPath and, on a brand new container, writes
// it into that volume first (see the state == nil case below).
func (c *Controller) reconcileEngine(ctx context.Context, desired *store.DesiredDatabase, env map[string]string, command []string, dataPath string, containerPort int, tlsMaterial *TLSMaterial, customize ...func(*docker.ContainerSpec)) (reconcile.Result, error) {
	image := ImageRef(desired.Engine, desired.Version)
	target := containerName(c.dbName)
	volName := dataVolumeName(c.dbName)
	// pitrActive gates every PITR-specific step below. Only Postgres (WAL) and
	// MySQL or MariaDB (binlog) implement it; any other engine with the flag
	// set still reconciles as it always has.
	pitrActive := SupportsPITR(desired.Engine) && desired.PITREnabled
	binlogActive := pitrActive && isMySQLFamily(desired.Engine)
	// Oplog capture shares the PITR label so toggling it replaces the container.
	oplogActive := desired.Engine == store.EngineMongoDB && desired.OplogTargetID != ""
	captureLabel := pitrActive || oplogActive

	c.prov.Start(dbprovision.StepDockerCheck, "checking Docker")
	state, err := c.runtime.InspectByName(ctx, target)
	if err != nil {
		if c.prov != nil {
			return c.waitForDocker(err), nil
		}
		return notReady("InspectFailed", err), fmt.Errorf("database/%s: inspect %q: %w", c.dbName, target, err)
	}
	c.prov.Done(dbprovision.StepDockerCheck, "Docker answered")

	// Before any mutation: a refused database is not touched beyond being stopped.
	if res, stop, err := c.fenceGate(ctx, desired, state); stop {
		return res, err
	}

	if dataPath != "" {
		c.prov.Start(dbprovision.StepCreateVolume, volName)
		fresh := state == nil
		if res, stop := c.settleVolume(ctx, desired, volName, fresh); stop {
			return res, nil
		}
		// A restored or copied volume can be root owned, which the capability free engine cannot repair.
		reclaim := desired.Engine == store.EngineDocumentDB && fresh && c.volumeExists(ctx, volName)
		if err := docker.EnsureVolumeFor(ctx, c.runtime, volName, c.volumeOwner(volName)); err != nil {
			return notReady(reasonVolumeFailed, err), fmt.Errorf("database/%s: ensure volume %q: %w", c.dbName, volName, err)
		}
		if reclaim {
			if err := c.chownVolume(ctx, volName); err != nil {
				return notReady(reasonVolumeFailed, err), fmt.Errorf("database/%s: %w", c.dbName, err)
			}
		}
		if err := c.markVolumeResolved(ctx, desired, fresh); err != nil {
			return notReady(reasonVolumeFailed, err), err
		}
		c.prov.Done(dbprovision.StepCreateVolume, volName)
	} else {
		c.prov.Skip(dbprovision.StepCreateVolume, "no persistent storage for this engine")
	}
	if pitrActive {
		if err := docker.EnsureVolumeFor(ctx, c.runtime, walArchiveVolumeName(c.dbName), c.volumeOwner(walArchiveVolumeName(c.dbName))); err != nil {
			return notReady(reasonVolumeFailed, err), fmt.Errorf("database/%s: ensure wal archive volume: %w", c.dbName, err)
		}
	}
	// mysqld aborts at startup if it cannot open its binlog, so the volume must be
	// owned by the server user before the container first mounts it.
	if binlogActive && (state == nil || !pitrEnabledFromLabel(state.Labels)) {
		if err := c.provisionBinlogVolume(ctx, walArchiveVolumeName(c.dbName)); err != nil {
			return notReady(reasonVolumeFailed, err), fmt.Errorf("database/%s: %w", c.dbName, err)
		}
	}

	spec := docker.ContainerSpec{
		Name:    target,
		Image:   image,
		Env:     env,
		Command: command,
		Volumes: []docker.VolumeMount{{Name: volName, ContainerPath: dataPath}},
		Labels:  map[string]string{pitrLabelKey: pitrLabelValue(captureLabel)},
		// Not compared against running containers, so changing it never recreates one.
		OomScoreAdj: oomScoreAdj(),
	}
	if dataPath == "" {
		// No persistence (Memcached): no data volume to create or mount.
		spec.Volumes = nil
	}
	// Newer official images drop privileges with setpriv, which needs SETPCAP
	// to shrink the bounding set; the minimal cap list leaves it out.
	spec.CapAdd = append(spec.CapAdd, "SETPCAP")
	attachPrivateNetwork(&spec, c.dbName)
	for _, fn := range customize {
		fn(&spec)
	}
	spec.RestartPolicy = c.restartPolicyFor(ctx)
	if c.prov != nil {
		spec.OnPull = c.prov.Pull
	}
	if tlsMaterial != nil {
		spec.Labels[tlsCertLabelKey] = tlsCertLabel(desired.Engine, desired.Version)
		spec.Volumes = append(spec.Volumes, docker.VolumeMount{
			Name: certsVolumeName(c.dbName), ContainerPath: certsMountPath, ReadOnly: true,
		})
	}
	if pitrActive {
		archivePath := postgresWALArchivePath
		if binlogActive {
			archivePath = MySQLBinlogPath
		}
		spec.Volumes = append(spec.Volumes, docker.VolumeMount{
			Name: walArchiveVolumeName(c.dbName), ContainerPath: archivePath,
		})
	}
	if c.meshDNSFn != nil {
		spec.DNS = c.meshDNSFn()
	} else if c.meshDNSAddr != "" {
		spec.DNS = []string{c.meshDNSAddr}
	}
	// PubliclyAccessible/PublicPort (migrations/0026_database_public_access.sql):
	// bind the engine's own container port to the host port
	// SetDatabasePublicAccess already assigned, so an operator's own
	// database GUI tool can reach it directly. Nil/empty otherwise,
	// byte-identical to every database before this field existed:
	// internal-network-only, the same as an application container that
	// declares no port. PublicBindAddress (migrations/0099) picks which
	// interface that host port binds to; store.SetDatabasePublicAccess
	// already validated and resolved it to a concrete value, so a Resolve
	// error here would mean stored state got corrupted some other way.
	if desired.PubliclyAccessible && desired.PublicPort != 0 {
		hostIP, err := bindaddr.Resolve(desired.PublicBindAddress)
		if err != nil {
			return notReady("BindAddressInvalid", err), fmt.Errorf("database/%s: public bind address: %w", c.dbName, err)
		}
		spec.Ports = []docker.PortBinding{{ContainerPort: containerPort, HostPort: desired.PublicPort, HostIP: hostIP}}
		spec.Labels[publicBindLabelKey] = hostIP + ":" + strconv.Itoa(desired.PublicPort)
	}
	meshPort := containerPort
	if tlsMaterial != nil && !c.tlsOptional {
		if p, ok := TLSContainerPort(desired.Engine); ok {
			meshPort = p
		}
	}
	if b, ok := c.meshBinding(ctx, desired, state, meshPort); ok {
		spec.Ports = append(spec.Ports, b)
	}
	if b, ok := c.poolerMeshBinding(ctx, desired, state); ok {
		spec.Ports = append(spec.Ports, b)
	}
	if desired.Resources != nil {
		spec.Resources = &docker.Resources{
			MemoryBytes:     desired.Resources.MemoryBytes,
			NanoCPUs:        desired.Resources.NanoCPUs,
			SwapMemoryBytes: desired.Resources.SwapMemoryBytes,
			CPUSetCPUs:      desired.Resources.CPUSetCPUs,
		}
	}

	// An agent older than the labels field reports none, so a label mismatch
	// there is unknowable: adopt the container rather than recreate it.
	outdated := state != nil && c.agentOutdated(ctx, desired.NodeID)
	labelsKnown := state != nil && !state.LabelsUnknown && !outdated
	// A running container whose tuning args are about to change is the healthy
	// baseline a failed start of the new args may roll back to.
	prevParams, prevRunning, sameImage := "", state != nil && state.Running, false
	if state != nil {
		prevParams = state.Labels[engineParamsLabelKey]
		sameImage = docker.SameImageRef(state.Image, image)
	}

	if c.fence != nil {
		if spec.Labels == nil {
			spec.Labels = map[string]string{}
		}
		spec.Labels[fenceEpochLabelKey] = strconv.FormatUint(c.fence.Epoch, 10)
	}

	// An image swap can change who must read the key, so it is rewritten before the replacement starts.
	// An agent with unknown labels cannot say who owns the key, so it is rewritten too.
	reissueCerts := func() error {
		if tlsMaterial == nil || (labelsKnown && state.Labels[tlsCertLabelKey] == spec.Labels[tlsCertLabelKey]) {
			return nil
		}
		if err := c.provisionCerts(ctx, c.dbName, desired.Engine, desired.Version, tlsMaterial); err != nil {
			return &certsError{err}
		}
		return nil
	}

	justDeployed := false
	switch {
	case state == nil:
		c.prov.Start(dbprovision.StepCredentials, "")
		if tlsMaterial != nil {
			// Only on a brand new container: the certs volume is stable
			// across replacements (see containerName's own doc comment on
			// why this controller never runs two containers against the
			// same volume), so an already-provisioned database never needs
			// this again, matching the "generate at creation time, not
			// every reconcile pass" invariant WithTLS's own doc comment
			// establishes.
			if err := docker.EnsureVolumeFor(ctx, c.runtime, certsVolumeName(c.dbName), c.volumeOwner(certsVolumeName(c.dbName))); err != nil {
				return notReady("VolumeFailed", err), fmt.Errorf("database/%s: ensure certs volume: %w", c.dbName, err)
			}
			if err := c.provisionCerts(ctx, c.dbName, desired.Engine, desired.Version, tlsMaterial); err != nil {
				return notReady("TLSProvisionFailed", err), fmt.Errorf("database/%s: %w", c.dbName, err)
			}
		}
		c.prov.Done(dbprovision.StepCredentials, "credentials ready")
		if err := c.createAndStart(ctx, spec); err != nil {
			reason := "CreateFailed"
			var startErr *startAfterCreateError
			if errors.As(err, &startErr) {
				reason = "StartFailedAfterCreate"
			}
			return notReady(reason, err), fmt.Errorf("database/%s: %w", c.dbName, err)
		}
		justDeployed = true

	case c.needsFencedRecreate(state, labelsKnown):
		if err := c.replaceContainer(ctx, state, spec, reissueCerts); err != nil {
			return replaceFailure(c.dbName, err)
		}
		justDeployed = true

	case !docker.SameImageRef(state.Image, image):
		// Sequential replace, never concurrent: see containerName's doc
		// comment for why a database controller cannot use
		// application.Controller's create-alongside-then-remove-old
		// blue-green pattern.
		if err := c.replaceContainer(ctx, state, spec, reissueCerts); err != nil {
			return replaceFailure(c.dbName, err)
		}
		justDeployed = true

	case labelsKnown && tlsMaterial != nil && state.Labels[tlsCertLabelKey] != spec.Labels[tlsCertLabelKey]:
		if err := c.replaceContainer(ctx, state, spec, reissueCerts); err != nil {
			return replaceFailure(c.dbName, err)
		}
		justDeployed = true

	case labelsKnown && tlsMaterial == nil && c.tlsDisabled && state.Labels[tlsCertLabelKey] != "":
		if err := c.replaceContainer(ctx, state, spec); err != nil {
			return replaceFailure(c.dbName, err)
		}
		justDeployed = true

	case labelsKnown && spec.Labels[redisAccessLabelKey] != state.Labels[redisAccessLabelKey]:
		// TLS mode or password changed: both live in the command line.
		if err := c.replaceContainer(ctx, state, spec); err != nil {
			return replaceFailure(c.dbName, err)
		}
		justDeployed = true

	case labelsKnown && pitrEnabledFromLabel(state.Labels) != captureLabel:
		// Toggling PITREnabled: pitrLabelKey's own doc comment explains
		// why a label, not a live command/env diff, is what detects this.
		// Same sequential replace as an image change: the container needs
		// the wal-archive volume mounted (or unmounted) and its command
		// rebuilt with (or without) archive_mode, neither of which can be
		// applied to a running container in place.
		if err := c.replaceContainer(ctx, state, spec); err != nil {
			return replaceFailure(c.dbName, err)
		}
		justDeployed = true

	case labelsKnown && spec.Labels[engineParamsLabelKey] != state.Labels[engineParamsLabelKey]:
		// A newly applied tuning set; staging alone never changes this label.
		if err := c.replaceContainer(ctx, state, spec); err != nil {
			return replaceFailure(c.dbName, err)
		}
		justDeployed = true

	case labelsKnown && spec.Labels[engineConfigLabelKey] != "" && state.Labels[engineConfigLabelKey] != spec.Labels[engineConfigLabelKey] &&
		// Unreadable TLS material must not read as a config change and downgrade.
		(tlsMaterial != nil || c.tlsDisabled || state.Labels[tlsCertLabelKey] == ""):
		// Start command or env layout changed (boot script, memory flag):
		// neither can be applied to a running container in place.
		if err := c.replaceContainer(ctx, state, spec); err != nil {
			return replaceFailure(c.dbName, err)
		}
		justDeployed = true

	case !outdated && state.Running && !portsMatch(state.Ports, spec.Ports):
		// Docker bakes a container's published ports into its create-time
		// HostConfig; toggling public access or changing the assigned
		// port can't be applied to a running container in place, so this
		// takes the same sequential replace path an image change does.
		// Only compared while state.Running: a stopped container reports
		// no observed ports at all (docker.ContainerState.Ports' own doc
		// comment), so there is nothing meaningful to diff against desired
		// here; the stopped cases below use the public-bind label, or for
		// a container without one, a start that fails on a taken port.
		if err := c.replaceContainer(ctx, state, spec); err != nil {
			return replaceFailure(c.dbName, err)
		}
		justDeployed = true

	case !outdated && state.Running && onDefaultBridge(state) && len(spec.Ports) > 0:
		// Published ports follow the create-time gateway network, so a
		// container with ports is recreated rather than moved live.
		if err := c.replaceContainer(ctx, state, spec); err != nil {
			return replaceFailure(c.dbName, err)
		}
		justDeployed = true

	case labelsKnown && !state.Running && state.Labels[publicBindLabelKey] != "" && state.Labels[publicBindLabelKey] != spec.Labels[publicBindLabelKey]:
		// A stopped container reports no ports, and one that cannot bind its old port never starts again.
		if err := c.replaceContainer(ctx, state, spec); err != nil {
			return replaceFailure(c.dbName, err)
		}
		justDeployed = true

	case !state.Running:
		if res, stop := c.crashGate(ctx, target); stop {
			return res, nil
		}
		if err := c.startFenced(ctx, state.ID); err != nil {
			// A container left over from a refused OOM score never starts, so it is rebuilt.
			if !oomScoreRefused(spec, err) && (!labelsKnown || state.Labels[publicBindLabelKey] != "" || !portTaken(err)) {
				return notReady("StartFailed", err), fmt.Errorf("database/%s: restart %q: %w", c.dbName, target, err)
			}
			// An unlabelled container may hold an old port, so rebuild it with the current one.
			if err := c.replaceContainer(ctx, state, spec); err != nil {
				return replaceFailure(c.dbName, err)
			}
		}
		justDeployed = true
	}
	if !justDeployed && state.Running {
		if err := c.leaveDefaultBridge(ctx, state); err != nil {
			return notReady("PrivateNetworkFailed", err), fmt.Errorf("database/%s: %w", c.dbName, err)
		}
	}

	if justDeployed {
		state, err = c.runtime.InspectByName(ctx, target)
		if err != nil {
			return notReady("InspectFailed", err), fmt.Errorf("database/%s: re-inspect %q after start: %w", c.dbName, target, err)
		}
		c.watchParamsStart(prevRunning && labelsKnown && sameImage, prevParams, spec.Labels[engineParamsLabelKey])
		if state == nil || !state.Running {
			c.noteVanished(spec.Labels[engineParamsLabelKey])
			return notReady("VanishedAfterStart", nil), fmt.Errorf("database/%s: %q not running immediately after starting it", c.dbName, target)
		}
	}
	if err := c.syncRestartPolicy(ctx, state, desired.NodeID); err != nil {
		return notReady(reasonFenceUnknown, err), fmt.Errorf("database/%s: %w", c.dbName, err)
	}
	if res, ok := c.probeReady(ctx, state, desired.Engine, meshPort); !ok {
		return res, nil
	}
	c.prov.Start(dbprovision.StepApplySettings, settingsSummary(desired))
	c.prov.Done(dbprovision.StepApplySettings, settingsSummary(desired))

	if pitrActive && !binlogActive {
		if err := c.ensureWALArchiveWritable(ctx, target); err != nil {
			return notReady("PITRVolumePermissionsFailed", err), fmt.Errorf("database/%s: %w", c.dbName, err)
		}
	}

	if justDeployed {
		return withAgentNote(ready("Deployed"), outdated), nil
	}
	return withAgentNote(ready("AlreadyRunning"), outdated), nil
}

// ensureWALArchiveWritable chowns postgresWALArchivePath to the
// postgres image's own postgres user/group inside target, root:root by
// default the moment a fresh named Docker volume is first mounted (no.
func (c *Controller) ensureWALArchiveWritable(ctx context.Context, target string) error {
	rc, err := c.runtime.Exec(ctx, target, []string{"chown", "-R", "postgres:postgres", postgresWALArchivePath})
	if err != nil {
		return fmt.Errorf("chown wal archive volume: %w", err)
	}
	defer func() {
		_ = rc.Close()
	}()
	if _, err := io.Copy(io.Discard, rc); err != nil {
		return fmt.Errorf("chown wal archive volume: %w", err)
	}
	return nil
}

// startAfterCreateError marks a createAndStart failure in the Start step,
// after Create already succeeded, so reconcileEngine can report the
// half-succeeded case under its own condition reason instead of the
// plain create-failure one.
type startAfterCreateError struct {
	id  string
	err error
}

func (e *startAfterCreateError) Error() string { return e.err.Error() }
func (e *startAfterCreateError) Unwrap() error { return e.err }

// createAndStart retries without the OOM score when the runtime refuses it, so a replace cannot leave the database down.
func (c *Controller) createAndStart(ctx context.Context, spec docker.ContainerSpec) error {
	err := c.createAndStartOnce(ctx, spec)
	if !oomScoreRefused(spec, err) {
		return err
	}
	var startErr *startAfterCreateError
	if errors.As(err, &startErr) {
		if rerr := c.runtime.Remove(ctx, startErr.id, true); rerr != nil {
			return errors.Join(err, fmt.Errorf("remove %q to retry without the OOM score: %w", spec.Name, rerr))
		}
	}
	oomRefusedLog.Do(func() {
		slog.Warn("database: the container runtime refused the OOM score, creating without it", slog.String("container", spec.Name), slog.String("env", EnvOomScoreAdj), slog.String("error", err.Error()))
	})
	spec.OomScoreAdj = 0
	return c.createAndStartOnce(ctx, spec)
}

func (c *Controller) createAndStartOnce(ctx context.Context, spec docker.ContainerSpec) error {
	c.prov.Start(dbprovision.StepCreateContainer, spec.Name)
	if spec.Network != nil {
		if _, err := c.runtime.EnsureNetwork(ctx, spec.Network.Name); err != nil {
			return fmt.Errorf("ensure private network %q: %w", spec.Network.Name, err)
		}
	}
	if err := c.checkHome(ctx); err != nil {
		return fmt.Errorf("create %q: %w", spec.Name, err)
	}
	id, err := c.runtime.Create(ctx, spec)
	if err != nil {
		return fmt.Errorf("create %q: %w", spec.Name, err)
	}
	// Create pulls the image, so a move or a stop may have landed since the check above.
	if herr := c.checkHome(ctx); herr != nil {
		// Removes the container only: the data volume always stays.
		if rerr := c.runtime.Remove(ctx, id, true); rerr != nil {
			slog.Warn("database: superseded container not removed", slog.String("container", spec.Name), slog.String("error", rerr.Error()))
		}
		return fmt.Errorf("start %q after create: %w", spec.Name, herr)
	}
	c.prov.Done(dbprovision.StepCreateContainer, spec.Name)
	c.prov.Start(dbprovision.StepStart, spec.Name)
	if err := c.startFenced(ctx, id); err != nil {
		return &startAfterCreateError{id: id, err: fmt.Errorf("start %q after create: %w", spec.Name, err)}
	}
	c.prov.Done(dbprovision.StepStart, spec.Name)
	return nil
}

// pullBeforeReplace fails a replace while the old container still serves. A node
// that cannot pull on request is not blocked.
func (c *Controller) pullBeforeReplace(ctx context.Context, spec docker.ContainerSpec) error {
	p, ok := c.runtime.(docker.ImagePuller)
	if !ok {
		return nil
	}
	row, err := c.store.GetDesiredDatabase(ctx, c.dbName)
	if err != nil || row == nil {
		return errors.Join(errors.New("read desired state before pull"), err)
	}
	before := *row
	if err := p.PullImage(ctx, spec.Image, spec.RegistryAuth); err != nil && !errors.Is(err, docker.ErrCannotPrePull) {
		return fmt.Errorf("pull %q before replace: %w", spec.Image, err)
	}
	// A pull can take minutes, and the spec was built from the earlier state.
	after, err := c.store.GetDesiredDatabase(ctx, c.dbName)
	if err != nil || after == nil {
		return errors.Join(errors.New("read desired state after pull"), err)
	}
	if !reflect.DeepEqual(before, *after) {
		return fmt.Errorf("desired state changed during the pull: %w", errPlacedElsewhere)
	}
	return nil
}

// replaceContainer stops and removes an existing container whose image
// no longer matches desired state, then creates and starts the
// replacement. Strictly sequential (stop and remove complete before
// create begins) so the data volume is never mounted by two containers
// at once.
// prepare runs once the replace is allowed, while the old container is still in place.
func (c *Controller) replaceContainer(ctx context.Context, old *docker.ContainerState, spec docker.ContainerSpec, prepare ...func() error) error {
	if err := c.requireVolume(ctx, dataVolumeName(c.dbName), spec); err != nil {
		return err
	}
	if err := c.pullBeforeReplace(ctx, spec); err != nil {
		return err
	}
	if err := c.shared.guard(c.dbName).allow(c.clock()); err != nil {
		return err
	}
	for _, fn := range prepare {
		if err := fn(); err != nil {
			return err
		}
	}
	if old.Running {
		grace := defaultStopTimeout
		if spec.StopTimeoutSeconds != nil {
			grace = time.Duration(*spec.StopTimeoutSeconds) * time.Second
		}
		if err := c.runtime.Stop(ctx, old.ID, grace); err != nil {
			return fmt.Errorf("stop %q before replace: %w", old.Name, err)
		}
	}
	if err := c.runtime.Remove(ctx, old.ID, true); err != nil {
		return fmt.Errorf("remove %q before replace: %w", old.Name, err)
	}
	return c.createAndStart(ctx, spec)
}

// portsMatch reports whether observed (a running container's actual
// published ports, docker.ContainerState.Ports) and desired (the
// ContainerSpec.Ports this controller would create) describe the same
// set of bindings, so reconcileEngine knows whether a public-access
// toggle, a port change, or a bind-address change needs a replace.
// Protocol is normalized ("" and "tcp" are the same binding): spec.Ports
// built by this package never sets Protocol explicitly, while Docker's
// own observed ports always report a concrete one. HostIP is compared
// as-is, not normalized: a container created before
// migrations/0104_database_public_bind_address.sql (no explicit HostIP,
// Docker's own implicit dual-stack bind) observes as two bindings, one
// per address family, which never equals desired's single explicit one,
// so the first reconcile pass after upgrade replaces it onto the new,
// narrower explicit bind. Intentional, not a bug: see that migration's
// own doc comment for why existing exposure is preserved (as "public"),
// just no longer implicit.
func portsMatch(observed, desired []docker.PortBinding) bool {
	return reflect.DeepEqual(normalizedPortSet(observed), normalizedPortSet(desired))
}

func normalizedPortSet(ports []docker.PortBinding) map[docker.PortBinding]bool {
	set := make(map[docker.PortBinding]bool, len(ports))
	for _, p := range ports {
		proto := p.Protocol
		if proto == "" {
			proto = "tcp"
		}
		set[docker.PortBinding{ContainerPort: p.ContainerPort, HostPort: p.HostPort, HostIP: p.HostIP, Protocol: proto}] = true
	}
	return set
}

// dockerImageMapping holds engines whose registry id (see
// database_engines.yaml) doesn't match its Docker image name; any id
// absent here is used as its own image name.
var dockerImageMapping = map[string]string{
	store.EngineMongoDB: "mongo",
	// Taken unmodified from the project registry, never rebuilt here.
	store.EngineDocumentDB:  "ghcr.io/documentdb/documentdb/documentdb-local",
	store.EngineDynamoDB:    "amazon/dynamodb-local",
	store.EngineKeyDB:       "eqalpha/keydb",
	store.EngineDragonfly:   "docker.dragonflydb.io/dragonflydb/dragonfly",
	store.EngineValkey:      "valkey/valkey",
	store.EngineMeilisearch: "getmeili/meilisearch",
	store.EngineQdrant:      "qdrant/qdrant",
	store.EngineTypesense:   "typesense/typesense",
	// ClickHouse's own registry namespace, not a Docker Official Image:
	// clickhouse/clickhouse-server is what upstream publishes.
	store.EngineClickHouse: "clickhouse/clickhouse-server",
}

// postgresCommand overrides the postgres image's default CMD ("postgres"
// with no args) to always set log_min_duration_statement (see
// internal/slowquery's package doc comment for what reads these lines
// back out), plus TLS and PITR via -c flags rather than a mounted
// postgresql.conf when applicable: the entrypoint script only runs its
// full initialization path when it recognizes the first argument as
// "postgres", which every branch below preserves.
//
// archive_timeout=60 forces even an idle database to archive its current
// WAL segment at least once a minute: without it, a database that goes
// quiet after a write could sit with that write parked in an
// unarchived segment indefinitely, which would make the PITR
// recoverable window's live upper bound (internal/backup's
// ContainerBaseBackuper.RecoverableWindowEnd, which forces its own
// pg_switch_wal on demand) the only thing keeping it current rather than
// archiving progressing on its own between restore attempts.
func postgresCommand(tls *TLSMaterial, slowQueryThresholdMs int, pitrEnabled bool) []string {
	command := []string{
		"postgres",
		"-c", "log_min_duration_statement=" + strconv.Itoa(slowQueryThresholdMs),
	}
	if tls != nil {
		command = append(command,
			"-c", "ssl=on",
			"-c", "ssl_cert_file="+certsMountPath+"/"+tlsCertFile,
			"-c", "ssl_key_file="+certsMountPath+"/"+tlsKeyFile,
		)
	}
	if pitrEnabled {
		command = append(command,
			"-c", "wal_level=replica",
			"-c", "archive_mode=on",
			"-c", "archive_timeout=60",
			"-c", "archive_command=test ! -f "+postgresWALArchivePath+"/%f && cp %p "+postgresWALArchivePath+"/%f",
		)
	}
	return command
}

// MySQLSlowQueryLogPath is where mysqlCommand directs the slow query log
// inside the container's own writable data directory. Not the
// container's stdout/stderr: MySQL 8's FILE log sink cannot reliably
// open /dev/stderr (confirmed against a real container: "Could not use
// /dev/stderr for logging, error 2"), so internal/api's slow-queries
// handler execs into the container to read this file directly instead
// of going through the Docker log stream database_logs.go uses.
const MySQLSlowQueryLogPath = "/var/lib/mysql/slow-query.log"

// mysqlCommand overrides the mysql image's default CMD to enable the
// slow query log at MySQLSlowQueryLogPath; internal/slowquery's
// ParseMySQL reads it back out. long-query-time is MySQL's own flag
// name and takes seconds as a float, so thresholdMs is converted here.
func mysqlCommand(thresholdMs int, tls *TLSMaterial, pitrEnabled bool) []string {
	longQueryTimeSec := strconv.FormatFloat(float64(thresholdMs)/1000, 'f', -1, 64)
	command := []string{
		"--slow-query-log=1",
		"--long-query-time=" + longQueryTimeSec,
		"--slow-query-log-file=" + MySQLSlowQueryLogPath,
		"--log-output=FILE",
	}
	if tls != nil {
		command = append(command, "--ssl-cert="+certsMountPath+"/"+tlsCertFile, "--ssl-key="+certsMountPath+"/"+tlsKeyFile)
	}
	if pitrEnabled {
		command = append(command, mysqlBinlogFlags()...)
	}
	return command
}

// mongoCommand serves TLS next to plaintext (preferTLS) so tools that connect
// without it, including the backup commands, keep working.
func mongoCommand(tls *TLSMaterial) []string {
	if tls == nil {
		return nil
	}
	// mongod refuses TLS without a chain of trust; the self-signed certificate is its own CA.
	return []string{
		"--tlsMode", "preferTLS",
		"--tlsCertificateKeyFile", certsMountPath + "/" + tlsPEMFile,
		"--tlsCAFile", certsMountPath + "/" + tlsCertFile,
		"--tlsAllowConnectionsWithoutCertificates",
	}
}

// Server binaries for the Redis TLS flag builder; the KeyDB image ships no redis-server.
const (
	redisServerBin  = "redis-server"
	valkeyServerBin = "valkey-server"
	keydbServerBin  = "keydb-server"
	keydbConfPath   = "/etc/keydb/keydb.conf"
)

// redisCommandAndPort returns Redis's own container command and the port
// it should be reached on. With tls nil this is nil/redisContainerPort,
// byte-identical to every Redis database before this feature existed.
// With tls set, --port 0 disables Redis's plaintext port entirely (there
// is no partial-TLS state where both ports serve) and --tls-auth-clients
// no skips requiring a CA certificate no client here needs, since
// resolveDatabaseURL (internal/reconcile/application) never verifies
// this certificate's issuer, only that the connection is encrypted.
func redisCommandAndPort(tls *TLSMaterial, bin string) ([]string, int) {
	return redisServerArgs(tls, false, "", bin)
}

// dragonflyCommand overrides the image's default CMD: its entrypoint.sh
// prepends the "dragonfly" binary itself whenever the first arg starts
// with "-", so this is passed as flags only, matching Dragonfly's own
// documented invocation (--dbfilename without a "dragonfly" prefix).
func dragonflyCommand(threads string, tls *TLSMaterial) []string {
	cmd := []string{"--dbfilename", "dump"}
	if n, err := strconv.Atoi(threads); err == nil && n > 0 {
		cmd = append(cmd, "--proactor_threads", strconv.Itoa(n))
	}
	return append(cmd, dragonflyTLSFlags(tls)...)
}

// dragonflyTLSFlags serves TLS on the normal port. Dragonfly refuses to start
// with TLS and no password, so the password reaches it through DFLY_requirepass (see dragonflyAccess).
func dragonflyTLSFlags(tls *TLSMaterial) []string {
	if tls == nil {
		return nil
	}
	return []string{
		"--tls",
		"--tls_cert_file", certsMountPath + "/" + tlsCertFile,
		"--tls_key_file", certsMountPath + "/" + tlsKeyFile,
		"--no_tls_on_admin_port",
	}
}

// EnvDragonflyProactorThreads caps Dragonfly's io threads (default: one per
// CPU). Dragonfly refuses to start when threads times 256MiB exceeds the memory
// available, which a many-core host with little RAM hits.
const EnvDragonflyProactorThreads = "APP_DRAGONFLY_PROACTOR_THREADS"

// dockerImageFor returns the Docker image name for engine, applying
// dockerImageMapping where the registry id and image name diverge.
func dockerImageFor(engine string) string {
	if image, ok := dockerImageMapping[engine]; ok {
		return image
	}
	return engine
}

func versionOrDefault(v string) string {
	if v == "" {
		return "latest"
	}
	return v
}

// containerName derives this database's container name from the
// database name alone, deliberately not from a hash of image/version the
// way application.containerName derives an application container's name
// from its image.
//
// application.Controller runs an old and a new image side by side during
// a blue-green cutover because an application container is stateless:
// two of them existing briefly is harmless. A database container is not
// stateless. It holds exclusive read-write ownership of a data volume,
// and two engine instances mounting that same volume concurrently risks
// real, unrecoverable data corruption, not just a wasted container. So
// this controller keeps exactly one container name per database and,
// when the desired image changes (an engine version bump), replaces it
// in place: stop, remove, then create, strictly sequential, never two
// containers holding the volume at once. See replaceContainer.
func containerName(dbName string) string {
	return "db-" + dbName
}

// dataVolumeName is the named Docker volume backing dbName's data,
// stable across container replacements (engine version bumps) so an
// upgrade doesn't start the new version against an empty volume. Never
// removed by this package, including by Teardown: docker.Runtime has no
// RemoveVolume method today, the same gap handleDeleteDatabase's own doc
// comment already documents for an ordinary database delete.
func dataVolumeName(dbName string) string {
	return "db-" + dbName + "-data"
}

// walArchiveVolumeName is the named Docker volume backing dbName's
// archived Postgres WAL segments (postgresCommand's archive_command
// writes into it, postgresWALArchivePath's own doc comment describes the
// full round trip): mounted only while store.DesiredDatabase.PITREnabled
// is true, but never removed once created, the same "stable across
// replacements, no RemoveVolume method today" reasoning dataVolumeName's
// own doc comment gives. Duplicated in internal/backup's PITRRunner with
// its own cross-referencing doc comment, the same "duplicate a small,
// stable format instead of a real cross-package import" tradeoff
// internal/api's databaseContainerName already documents for
// containerName above.
func walArchiveVolumeName(dbName string) string {
	return "db-" + dbName + "-wal-archive"
}

func ready(reason string) reconcile.Result {
	return reconcile.Result{Conditions: []reconcile.Condition{{
		Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionTrue, Reason: reason,
	}}}
}

func notReady(reason string, err error) reconcile.Result {
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	return reconcile.Result{Conditions: []reconcile.Condition{{
		Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionFalse, Reason: reason, Message: msg,
	}}}
}

func unknownResult(reason string) reconcile.Result {
	return reconcile.Result{Conditions: []reconcile.Condition{{
		Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionUnknown, Reason: reason,
	}}}
}

// credentialsBlockedResult is the condition every credentialed engine
// reports when it has no usable credentials: no container starts rather
// than running unauthenticated. See the package doc comment.
func credentialsBlockedResult() reconcile.Result {
	return reconcile.Result{Conditions: []reconcile.Condition{{
		Type:   reconcile.ConditionTypeReady,
		Status: reconcile.ConditionFalse,
		Reason: "CredentialsNotConfigured",
		Message: "no credentials available for this database; either the control plane has no secrets master key configured, " +
			"or generating/resolving this database's own credentials failed, so no container is started rather than running it unauthenticated",
	}}}
}

// volumeOwner tags a database's volumes so another app cannot adopt them.
func (c *Controller) volumeOwner(volName string) docker.VolumeOwner {
	return docker.VolumeOwner{App: "database/" + c.dbName, Name: volName}
}
