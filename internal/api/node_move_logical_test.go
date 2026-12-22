package api

import (
	"context"
	goruntime "runtime"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/nodemove"
	"github.com/glincker/levelrail/internal/store"
)

func TestDataMethodAcrossArchitectures(t *testing.T) {
	other := "amd64"
	if goruntime.GOARCH == other {
		other = "arm64"
	}
	tests := []struct {
		name, engine, arch string
		want               string
		refused            bool
	}{
		{"same arch copies the volume", store.EnginePostgres, goruntime.GOARCH, nodemove.MethodVolumeCopy, false},
		{"unknown arch copies the volume", store.EnginePostgres, "", nodemove.MethodVolumeCopy, false},
		{"postgres dumps", store.EnginePostgres, other, nodemove.MethodLogical, false},
		{"redis dumps", store.EngineRedis, other, nodemove.MethodLogical, false},
		{"clickhouse refuses", store.EngineClickHouse, other, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rt, db := newMoveArchRouter(t, tt.engine, tt.arch)
			got, err := (&moveExecutor{rt: rt}).dataMethod(context.Background(), store.NodeMoveKindDatabase, db, "", "node_b")
			if got != tt.want || nodemove.IsPermanent(err) != tt.refused {
				t.Fatalf("method = %q, err = %v", got, err)
			}
		})
	}
}

func TestCompareInventoryKeyspace(t *testing.T) {
	source := "# Keyspace\ndb0:keys=10,expires=2,avg_ttl=5"
	if err := backup.CompareInventory(store.EngineRedis, source, "db0:keys=9,expires=1"); err != nil {
		t.Fatalf("lapsed keys must pass: %v", err)
	}
	if backup.CompareInventory(store.EngineRedis, source, "db0:keys=7") == nil {
		t.Fatal("lost keys must fail")
	}
	if backup.CompareInventory(store.EnginePostgres, "public.a=1", "public.a=0") == nil {
		t.Fatal("row count mismatch must fail")
	}
}

func newMoveArchRouter(t *testing.T, engine, targetArch string) (*Router, string) {
	t.Helper()
	ctx := context.Background()
	db := openTestDB(t)
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "data", Engine: engine, Version: "1"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveNode(ctx, store.Node{ID: "node_b", Name: "b", Status: store.NodeStatusOnline}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateNodeAgentInfo(ctx, "node_b", store.NodeAgentInfo{Arch: targetArch}, time.Now()); err != nil {
		t.Fatal(err)
	}
	return NewRouter(discardLogger(), testBrand(), db), "data"
}
