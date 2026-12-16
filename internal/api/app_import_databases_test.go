package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/appimport"
	"github.com/glincker/levelrail/internal/datamigrate"

	"github.com/glincker/levelrail/internal/store"
)

func composeImportBody(t *testing.T, databases string) string {
	t.Helper()
	file := `services:
  web:
    image: nginx:1.27-alpine
    ports: ["80"]
    environment:
      DATABASE_URL: postgres://app@db:5432/app
      REDIS_HOST: cache
  db:
    image: postgres:16-alpine
  cache:
    image: redis:7
`
	body, err := json.Marshal(map[string]string{"platform": "compose", "url": "file://compose", "snapshot": file, "project": "shop", "databases": databases})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func TestAppImportComposeManagedDatabases(t *testing.T) {
	h := newAppImportHarness(t)
	ctx := context.Background()

	v := h.view(h.call(http.MethodPost, appImportBase+"/sessions", composeImportBody(t, "managed")))
	web := v.item("web")
	if !web.Selected || len(v.Databases) != 2 || !v.Databases[0].Create || !v.Databases[1].Create {
		t.Fatalf("web selected=%v databases=%+v findings=%+v", web.Selected, v.Databases, web.Entry.Findings)
	}
	staged := h.view(h.call(http.MethodPost, appImportBase+"/sessions/"+v.ID+"/stage", `{}`))
	for _, c := range staged.Preflight.Checks {
		if c.ID == appimport.CheckDBHosts && c.Status == datamigrate.CheckFail {
			t.Errorf("db-hosts fails after the databases were created and linked: %s", c.Detail)
		}
	}

	dbs, _ := h.db.ListDesiredDatabases(ctx)
	svc, err := h.db.GetDesiredService(ctx, "web")
	if err != nil || len(dbs) != 2 {
		t.Fatalf("databases = %+v, app err = %v", dbs, err)
	}
	want := map[string]store.DatabaseEnvRef{"DATABASE_URL": {Database: "db", Field: "url"}, "REDIS_HOST": {Database: "cache", Field: "host"}}
	for key, ref := range want {
		got := svc.DatabaseEnv[key]
		if got.Database != ref.Database || got.Field != ref.Field {
			t.Errorf("%s = %+v, want %+v", key, got, ref)
		}
	}
}

func TestAppImportComposeSkipDatabases(t *testing.T) {
	h := newAppImportHarness(t)
	v := h.view(h.call(http.MethodPost, appImportBase+"/sessions", composeImportBody(t, "")))
	if len(v.Databases) != 2 || v.Databases[0].Create || v.Databases[1].Create || v.item("web").Selected {
		t.Fatalf("skip must keep the manual path: %+v", v.Databases)
	}
	if rec := h.call(http.MethodPut, appImportBase+"/sessions/"+v.ID+"/plan", `{"skip_databases":[]}`); !h.view(rec).Databases[0].Create {
		t.Fatalf("ticking again must create: %s", rec.Body.String())
	}
}
