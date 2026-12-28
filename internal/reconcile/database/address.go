package database

import "github.com/glincker/levelrail/internal/store"

// PostgresPasswordEnvKey, MySQLPasswordEnvKey, MongoPasswordEnvKey are the
// internal/secrets envKeys each engine's generated password is stored
// under, keyed by the database's own name as the secrets manager's
// "serviceName" (cmd/levelrail's postgresCredentialsFor and its two
// siblings). Exported and centralized here, not left as unexported
// consts in cmd/levelrail, so internal/deploy and
// internal/reconcile/application can resolve a { from: ... } env var's
// password against the exact same keys those credential generators
// already write, with no second copy of the string literals to drift.
const (
	PostgresPasswordEnvKey   = "postgres_password"
	MySQLPasswordEnvKey      = "mysql_password"
	MongoPasswordEnvKey      = "mongo_password"
	MariaDBPasswordEnvKey    = "mariadb_password"
	ClickHousePasswordEnvKey = "clickhouse_password"
	// ClickHouseExplorerPasswordEnvKey is the explorer's read-only login, never revealed by the API.
	ClickHouseExplorerPasswordEnvKey = "clickhouse_explorer_password" //nolint:gosec // a storage key name, not a credential
)

// ImageRef is the image:tag a database of engine and version runs.
func ImageRef(engine, version string) string {
	return imageRepo(engine, version) + ":" + ImageTag(engine, version)
}

// ContainerName exports containerName: the Docker container name dbName's
// managed database reconciles to, also the host part of a resolved
// { from: ... } env var (internal/reconcile/application's
// resolveDatabaseField).
func ContainerName(dbName string) string { return containerName(dbName) }

// ContainerPort returns the standard container port engine's image
// listens on, and whether engine is recognized.
func ContainerPort(engine string) (int, bool) {
	switch engine {
	case store.EnginePostgres:
		return postgresContainerPort, true
	case store.EngineRedis:
		return redisContainerPort, true
	case store.EngineMySQL:
		return mysqlContainerPort, true
	case store.EngineMongoDB:
		return mongoContainerPort, true
	case store.EngineDocumentDB:
		return documentdbContainerPort, true
	case store.EngineMariaDB:
		// MariaDB reuses the mysql image's port, same reason
		// controller.go's own MariaDB case reuses mysqlContainerPort.
		return mysqlContainerPort, true
	case store.EngineKeyDB:
		// KeyDB reuses the redis image's port, same reason
		// controller.go's own KeyDB case reuses redisContainerPort.
		return redisContainerPort, true
	case store.EngineValkey:
		return redisContainerPort, true
	case store.EngineDragonfly:
		// Dragonfly reuses the redis image's port, same reason
		// controller.go's own Dragonfly case reuses redisContainerPort.
		return redisContainerPort, true
	case store.EngineClickHouse:
		return clickhouseContainerPort, true
	case store.EngineMeilisearch, store.EngineQdrant, store.EngineTypesense:
		return searchLayouts[engine].Port, true
	case store.EngineMemcached:
		return memcachedContainerPort, true
	case store.EngineDynamoDB:
		return dynamoDBContainerPort, true
	case store.EngineNATS:
		return natsContainerPort, true
	case store.EngineRabbitMQ:
		return rabbitMQContainerPort, true
	default:
		return 0, false
	}
}

// PasswordSecretKey returns the internal/secrets envKey engine's
// generated password is stored under, and whether engine has a password
// at all: Redis runs passwordless (this package's own doc comment on
// why), so it reports ok=false rather than an empty key.
func PasswordSecretKey(engine string) (key string, ok bool) {
	switch engine {
	case store.EnginePostgres:
		return PostgresPasswordEnvKey, true
	case store.EngineMySQL:
		return MySQLPasswordEnvKey, true
	case store.EngineMongoDB, store.EngineDocumentDB:
		return MongoPasswordEnvKey, true
	case store.EngineMariaDB:
		return MariaDBPasswordEnvKey, true
	case store.EngineClickHouse:
		return ClickHousePasswordEnvKey, true
	case store.EngineMeilisearch:
		return MeilisearchAPIKeyEnvKey, true
	case store.EngineQdrant:
		return QdrantAPIKeyEnvKey, true
	case store.EngineTypesense:
		return TypesenseAPIKeyEnvKey, true
	case store.EngineNATS:
		return NATSPasswordEnvKey, true
	case store.EngineRabbitMQ:
		return RabbitMQPasswordEnvKey, true
	default:
		return "", false
	}
}

// TLSCertEnvKey, TLSKeyEnvKey are the internal/secrets envKeys a
// TLS-capable database's generated certificate and private key are
// stored under (cmd/levelrail's tlsMaterialFor), the same per-database
// keying PostgresPasswordEnvKey and its siblings already establish.
// Exported so internal/reconcile/application and internal/api can check
// whether TLS material exists for a given database without importing
// cmd/levelrail.
const (
	TLSCertEnvKey = "tls_cert"
	TLSKeyEnvKey  = "tls_key"
)

// SupportsTLS reports whether enabling TLS changes engine's injected
// connection values (scheme, port or query). Self-signed certificates, so
// clients either skip verification or trust the "tls_ca" field.
// MySQL, MariaDB and MongoDB are server side only, see ServerTLSEngine.
// Dragonfly serves TLS on its normal port and needs a password; Memcached's
// host:port connection value cannot tell a client to use TLS.
func SupportsTLS(engine string) bool {
	switch engine {
	case store.EnginePostgres, store.EngineRedis, store.EngineValkey, store.EngineKeyDB, store.EngineDragonfly,
		store.EngineClickHouse, store.EngineMeilisearch, store.EngineQdrant, store.EngineTypesense, store.EngineNATS:
		return true
	}
	return false
}

// ServerTLSEngine reports whether the server side of engine can terminate TLS here. Unlike SupportsTLS, MySQL and MariaDB clients opt in themselves, so no URL changes.
func ServerTLSEngine(engine string) bool {
	return SupportsTLS(engine) || engine == store.EngineMySQL || engine == store.EngineMariaDB || engine == store.EngineMongoDB
}

// TLSContainerPort returns the port engine's image listens on once TLS
// is enabled, which for Redis differs from ContainerPort's plaintext
// port (controller.go's own redisTLSContainerPort doc comment: --port 0
// disables the plaintext port entirely once TLS is on). Postgres
// negotiates TLS on its one existing port, so its value is identical to
// ContainerPort.
func TLSContainerPort(engine string) (int, bool) {
	switch engine {
	case store.EnginePostgres:
		return postgresContainerPort, true
	case store.EngineRedis, store.EngineValkey, store.EngineKeyDB:
		return redisTLSContainerPort, true
	case store.EngineDragonfly:
		return redisContainerPort, true
	case store.EngineClickHouse:
		return clickhouseTLSContainerPort, true
	case store.EngineNATS:
		return natsContainerPort, true
	case store.EngineMeilisearch, store.EngineQdrant, store.EngineTypesense:
		return searchLayouts[engine].Port, true
	default:
		return 0, false
	}
}

// SupportsField reports whether field is resolvable for a database of
// engine. The single source of truth internal/deploy.Pipeline.validateEnv
// (deploy-time) and internal/reconcile/application's resolveDatabaseField
// (reconcile-time) both defer to, so which fields work for which engine
// can never drift between the two.
func SupportsField(engine, field string) bool {
	switch field {
	case "url", "host", "port":
		_, ok := ContainerPort(engine)
		return ok
	case "username", "database":
		// NATS has a login but no named database.
		if engine == store.EngineNATS || engine == store.EngineRabbitMQ {
			return field == "username"
		}
		if store.IsRedisFamily(engine) || store.IsSearchEngine(engine) || engine == store.EngineMemcached || engine == store.EngineDynamoDB {
			return false
		}
		_, ok := ContainerPort(engine)
		return ok
	case "password":
		if SupportsRedisPassword(engine) {
			return true
		}
		_, ok := PasswordSecretKey(engine)
		return ok
	case "tls_ca", "ca":
		// The server certificate is self-signed, so it is its own trust anchor.
		return SupportsTLS(engine)
	case "tls_port":
		return SupportsTLS(engine) && engine != store.EnginePostgres && engine != store.EngineDragonfly && engine != store.EngineNATS
	case "direct_url":
		// Always bypasses the pooler, for migrations and session features.
		return engine == store.EnginePostgres
	case "read_url", "read_host", "read_port":
		// Only PostgreSQL has read copies.
		return engine == store.EnginePostgres
	default:
		return false
	}
}

// ClientScheme is the URL scheme drivers expect for engine: DocumentDB speaks the MongoDB wire protocol.
func ClientScheme(engine string) string {
	if engine == store.EngineDocumentDB {
		return "mongodb"
	}
	return engine
}

// DocumentDBClientQuery is the URI query the gateway needs while its certificate is self signed.
const DocumentDBClientQuery = "tls=true&tlsAllowInvalidCertificates=true&authSource=admin&directConnection=true"
