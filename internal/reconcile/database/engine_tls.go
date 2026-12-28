package database

import (
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// ServerCertPath is where a TLS-enabled engine finds its certificate. Exec
// helpers test for it to pick TLS or plaintext for the container they are in.
const ServerCertPath = certsMountPath + "/" + tlsCertFile

const serverKeyPath = certsMountPath + "/" + tlsKeyFile

const (
	// clickhouseTLSContainerPort and clickhouseNativeTLSPort are ClickHouse's conventional secure ports.
	clickhouseTLSContainerPort = 8443
	clickhouseNativeTLSPort    = 9440
	// clickhouseUID is the account clickhouse-server drops to, so it must own the key.
	clickhouseUID = 101
)

const clickhouseTLSConfigPath = "/etc/clickhouse-server/config.d/levelrail-tls.xml"

// tlsOwner returns who must own the key file for engine's server to read it.
func tlsOwner(engine, version string) int {
	// ref: 6f47a2254c72
	if engine == store.EngineClickHouse {
		return clickhouseUID
	}
	// Alpine based postgres images (TimescaleDB included) run the server as uid 70.
	if engine == store.EnginePostgres {
		if v, _, ok := lookupVariant(engine, version); strings.Contains(ImageTag(engine, version), "alpine") || (ok && v.Suffix == TimescaleDBSuffix) {
			return postgresAlpineUID
		}
	}
	return dbTLSUID
}

// tlsCertLabel differs per non-default key owner, so a container holding a key it cannot read is re-provisioned.
func tlsCertLabel(engine, version string) string {
	if tlsOwner(engine, version) == postgresAlpineUID {
		return tlsCertLabelValue + "-uid70"
	}
	return tlsCertLabelValue
}

// clickhouseTLSConfig drops plaintext HTTP and adds the secure ports. Plaintext
// native 9000 stays unpublished for the in-container backup and health clients.
func clickhouseTLSConfig() string {
	return "<clickhouse><http_port remove=\"remove\"/>" +
		"<https_port>" + strconv.Itoa(clickhouseTLSContainerPort) + "</https_port>" +
		"<tcp_port_secure>" + strconv.Itoa(clickhouseNativeTLSPort) + "</tcp_port_secure>" +
		"<openSSL><server>" +
		"<certificateFile>" + ServerCertPath + "</certificateFile>" +
		"<privateKeyFile>" + serverKeyPath + "</privateKeyFile>" +
		"<dhParamsFile remove=\"remove\"/>" +
		"<verificationMode>none</verificationMode>" +
		"</server></openSSL></clickhouse>"
}

// clickhouseServer returns the command and published port. Without TLS the
// command stays nil so existing containers are unchanged.
func clickhouseServer(material *TLSMaterial) ([]string, int) {
	if material == nil {
		return nil, clickhouseContainerPort
	}
	script := "printf '%s' " + shQuote(clickhouseTLSConfig()) + " > " + clickhouseTLSConfigPath + " && exec /entrypoint.sh"
	return []string{"sh", "-c", script}, clickhouseTLSContainerPort
}

// searchTLSEnv is the container env that turns on each search engine's own HTTPS listener.
func searchTLSEnv(engine string) map[string]string {
	switch engine {
	case store.EngineMeilisearch:
		return map[string]string{"MEILI_SSL_CERT_PATH": ServerCertPath, "MEILI_SSL_KEY_PATH": serverKeyPath}
	case store.EngineQdrant:
		return map[string]string{
			"QDRANT__SERVICE__ENABLE_TLS": "true",
			"QDRANT__TLS__CERT":           ServerCertPath,
			"QDRANT__TLS__KEY":            serverKeyPath,
		}
	case store.EngineTypesense:
		return map[string]string{"TYPESENSE_SSL_CERTIFICATE": ServerCertPath, "TYPESENSE_SSL_CERTIFICATE_KEY": serverKeyPath}
	default:
		return nil
	}
}

// searchTLSSpec adds the TLS env after the base spec, only when material exists.
func searchTLSSpec(engine string, material *TLSMaterial) func(*docker.ContainerSpec) {
	return func(spec *docker.ContainerSpec) {
		if material == nil {
			return
		}
		env := make(map[string]string, len(spec.Env))
		for k, v := range spec.Env {
			env[k] = v
		}
		for k, v := range searchTLSEnv(engine) {
			env[k] = v
		}
		spec.Env = env
	}
}
