package database

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func TestEngineTLSLeavesPlaintextSpecUnchanged(t *testing.T) {
	command, port := clickhouseServer(nil)
	if command != nil || port != clickhouseContainerPort {
		t.Fatalf("clickhouseServer(nil) = %v, %d", command, port)
	}
	for _, engine := range []string{store.EngineMeilisearch, store.EngineQdrant, store.EngineTypesense} {
		spec := docker.ContainerSpec{Env: map[string]string{"K": "v"}}
		searchTLSSpec(engine, nil)(&spec)
		if len(spec.Env) != 1 {
			t.Errorf("%s: plaintext env = %v", engine, spec.Env)
		}
		searchTLSSpec(engine, &TLSMaterial{})(&spec)
		if len(spec.Env) < 3 {
			t.Errorf("%s: tls env = %v", engine, spec.Env)
		}
		if !store.DatabaseTLSToggleable(engine) || store.DatabaseTLSEffective(engine, store.DatabaseTLSModeDefault) {
			t.Errorf("%s: want switchable and off by default", engine)
		}
	}
}

func TestClickHouseTLSServer(t *testing.T) {
	command, port := clickhouseServer(&TLSMaterial{})
	if port != clickhouseTLSContainerPort || len(command) != 3 || !strings.Contains(command[2], "<https_port>8443</https_port>") {
		t.Fatalf("clickhouseServer() = %v, %d", command, port)
	}
	if tlsOwner(store.EngineClickHouse, "25.3") != clickhouseUID || tlsOwner(store.EnginePostgres, "17") != dbTLSUID {
		t.Fatal("unexpected key owner")
	}
}

func TestTLSOwner_PostgresImageVariants(t *testing.T) {
	for version, want := range map[string]int{
		"16": dbTLSUID, "17-bookworm": dbTLSUID, "17-pgvector": dbTLSUID, "17-postgis": dbTLSUID,
		"16-alpine": postgresAlpineUID, "17-timescaledb": postgresAlpineUID,
	} {
		if got := tlsOwner(store.EnginePostgres, version); got != want {
			t.Errorf("tlsOwner(postgres, %q) = %d, want %d", version, got, want)
		}
	}
	if got := tlsOwner(store.EngineRedis, "7-alpine"); got != dbTLSUID {
		t.Errorf("tlsOwner(redis, 7-alpine) = %d, want %d", got, dbTLSUID)
	}
}
