package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/nodemove"
	"github.com/glincker/levelrail/internal/store"
)

func TestAppDataMethodWithDatabaseFiles(t *testing.T) {
	ctx := context.Background()
	rt, db, cookie := newMultiNodeRouter(t)
	for id, arch := range map[string]string{"x1": "x86_64", "x2": "amd64", "arm": "arm64", "unknown": ""} {
		seedMNNode(t, db, id, nil)
		if err := db.UpdateNodeAgentInfo(ctx, id, store.NodeAgentInfo{Arch: arch}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	apps := []struct{ name, image, path string }{
		{"pg", "pgvector/pgvector:pg16", "/data"},
		{"custom", "example/allinone:1", "/var/lib/mysql/"},
		{"files", "example/app:1", "/var/lib/mysql-files"},
		{"cache", "valkey/valkey:8", "/data"},
	}
	for _, a := range apps {
		svc := store.DesiredService{Name: a.name, Image: a.image, Volumes: []store.ServiceVolume{{Name: "app-" + a.name + "-data", ContainerPath: a.path}}}
		if err := db.SaveDesiredService(ctx, svc); err != nil {
			t.Fatal(err)
		}
		if err := db.UpdateServiceNode(ctx, a.name, "x1"); err != nil {
			t.Fatal(err)
		}
	}
	for _, a := range apps {
		portable := a.name == "files" || a.name == "cache"
		for _, to := range []string{"x2", "arm", "unknown"} {
			_, err := rt.moveExec().dataMethod(ctx, store.NodeMoveKindApp, a.name, "x1", to)
			if refused := !portable && to != "x2"; nodemove.IsPermanent(err) != refused || (!refused && err != nil) {
				t.Errorf("%s to %s: err = %v", a.name, to, err)
			}
		}
	}
	rec := mnDo(t, rt, cookie, http.MethodGet, "/api/v1/apps/pg/move/preview?node_id=arm", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "database files") {
		t.Fatalf("preview = %d %s", rec.Code, rec.Body.String())
	}
}
