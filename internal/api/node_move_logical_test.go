package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/nodefailure"
	"github.com/glincker/levelrail/internal/nodemove"
	"github.com/glincker/levelrail/internal/store"
)

func TestDataMethodAcrossArchitectures(t *testing.T) {
	const local, other = "x86_64", "arm64"
	tests := []struct {
		name, engine, daemon, arch string
		want                       string
		refused                    bool
	}{
		{"silent local daemon refuses", store.EnginePostgres, "", goruntime.GOARCH, "", true},
		{"same arch copies the volume", store.EnginePostgres, local, "amd64", nodemove.MethodVolumeCopy, false},
		{"unknown arch refuses", store.EnginePostgres, local, "", "", true},
		{"unknown arch with nothing on disk copies", store.EngineMemcached, local, "", nodemove.MethodVolumeCopy, false},
		{"postgres dumps", store.EnginePostgres, local, other, nodemove.MethodLogical, false},
		{"redis dumps", store.EngineRedis, local, other, nodemove.MethodLogical, false},
		{"clickhouse refuses", store.EngineClickHouse, local, other, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rt, db := newMoveArchRouter(t, tt.engine, tt.arch)
			rt.dockerPinger = archPinger{arch: tt.daemon}
			got, err := (&moveExecutor{rt: rt}).dataMethod(context.Background(), store.NodeMoveKindDatabase, db, "", "node_b")
			if got != tt.want || nodemove.IsPermanent(err) != tt.refused {
				t.Fatalf("method = %q, err = %v", got, err)
			}
		})
	}
}

func TestMovePreviewShowsUnknownCPUTypeRefusal(t *testing.T) {
	ctx := context.Background()
	rt, db, cookie := newMultiNodeRouter(t)
	for id, arch := range map[string]string{"n1": "x86_64", "n2": "amd64", "n3": ""} {
		seedMNNode(t, db, id, nil)
		if err := db.UpdateNodeAgentInfo(ctx, id, store.NodeAgentInfo{Arch: arch}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "data", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateDatabaseNode(ctx, "data", "n1"); err != nil {
		t.Fatal(err)
	}
	for target, allowed := range map[string]bool{"n2": true, "n3": false} {
		var got movePreviewResource
		rec := mnDo(t, rt, cookie, http.MethodGet, "/api/v1/databases/data/move/preview?node_id="+target, "")
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("preview = %d %s", rec.Code, rec.Body.String())
		}
		if got.Allowed != allowed || strings.Contains(got.Refusal, "CPU type") == allowed {
			t.Fatalf("preview to %s = %+v", target, got)
		}
	}
	if rec := mnDo(t, rt, cookie, http.MethodPost, "/api/v1/databases/data/move", `{"node_id":"n3"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("move = %d %s, want the same refusal", rec.Code, rec.Body.String())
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

func TestRestoreAfterNodeLossIgnoresCPUType(t *testing.T) {
	ctx := context.Background()
	rt, db, _ := newMultiNodeRouter(t)
	seedMNNode(t, db, "n1", nil)
	seedMNNode(t, db, "n2", nil)
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "data", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateDatabaseNode(ctx, "data", "n1"); err != nil {
		t.Fatal(err)
	}
	e := &failureExecutor{rt: rt, move: rt.moveExec()}
	got, err := e.PickTarget(ctx, nodefailure.Resource{Kind: store.NodeMoveKindDatabase, Name: "data"}, "n1", true)
	if err != nil || got != "n2" {
		t.Fatalf("target = %q, %v: a restore copies no files, so the CPU type must not matter", got, err)
	}
	rec := httptest.NewRecorder()
	rt.failureError(rec, fmt.Errorf("pick target: %w", &nodemove.BlockedError{Reason: "no room"}))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "no room") {
		t.Fatalf("blocked restore = %d %s, want 409 with the reason", rec.Code, rec.Body.String())
	}
}
