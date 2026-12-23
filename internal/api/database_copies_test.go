package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

func TestDatabaseCopiesAPI(t *testing.T) {
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	rt, db, cookie := newMultiNodeRouter(t)
	rt.secrets = secrets.NewManager(db, mk)
	rt.localNodeID = "n1"
	rt.dockerPinger = archPinger{arch: "x86_64"}
	seedMNNode(t, db, "n1", map[string]string{"zone": "a"})
	seedMNNode(t, db, "n2", map[string]string{"zone": "a"})
	ctx := context.Background()
	for _, d := range []store.DesiredDatabase{
		{Name: "orders", Engine: store.EnginePostgres, Version: "16"},
		{Name: "old", Engine: store.EnginePostgres, Version: "12"},
		{Name: "cache", Engine: store.EngineRedis, Version: "7"},
	} {
		if err := db.SaveDesiredDatabase(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	check := func(method, path, body string, code int, contains string) {
		t.Helper()
		rec := mnDo(t, rt, cookie, method, path, body)
		if rec.Code != code || !strings.Contains(rec.Body.String(), contains) {
			t.Fatalf("%s %s = %d %s, want %d containing %q", method, path, rec.Code, rec.Body.String(), code, contains)
		}
	}
	base := "/api/v1/databases/orders/copies"
	check(http.MethodPost, "/api/v1/databases/cache/copies", `{}`, http.StatusBadRequest, "only available for PostgreSQL")
	check(http.MethodPost, "/api/v1/databases/old/copies", `{}`, http.StatusBadRequest, "14 or newer")
	check(http.MethodPost, "/api/v1/databases/ghost/copies", `{}`, http.StatusNotFound, "database not found")
	// Both nodes share a zone, so there is nowhere to put a copy.
	check(http.MethodPost, base, `{}`, http.StatusConflict, "")

	seedMNNode(t, db, "n3", map[string]string{"zone": "b"})
	check(http.MethodPost, base, `{"zone":"c"}`, http.StatusConflict, "no eligible node")
	if port, err := db.GetDatabaseMeshPort(ctx, "orders"); err != nil || port != 0 {
		t.Fatalf("a refused add reserved mesh port %d, %v", port, err)
	}
	setArch := func(arch string) {
		t.Helper()
		if err := db.UpdateNodeAgentInfo(ctx, "n3", store.NodeAgentInfo{Arch: arch}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	check(http.MethodPost, base, `{}`, http.StatusConflict, "CPU type of the primary's node")
	setArch("riscv64")
	check(http.MethodPost, base, `{}`, http.StatusConflict, "needs the same CPU type")
	setArch("amd64")
	check(http.MethodPost, base, `{}`, http.StatusAccepted, `"node_id":"n3"`)
	check(http.MethodGet, base, "", http.StatusOK, `"state":"pending"`)
	if port, err := db.GetDatabaseMeshPort(ctx, "orders"); err != nil || port == 0 {
		t.Fatalf("mesh port = %d, %v", port, err)
	}
	check(http.MethodDelete, "/api/v1/databases/orders", "", http.StatusConflict, databaseHasCopiesMessage)
	check(http.MethodDelete, base+"/n1", "", http.StatusConflict, "primary")
	check(http.MethodDelete, base+"/n9", "", http.StatusNotFound, "no copy")
	check(http.MethodDelete, base+"/n3", "", http.StatusAccepted, `"state":"removing"`)
}
