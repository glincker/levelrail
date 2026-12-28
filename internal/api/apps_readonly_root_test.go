package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

const readOnlyRootBody = `{"resources":{"memory_bytes":536870912,"read_only_rootfs":true}}`

func TestUpdateApp_ReadOnlyRootGates(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, db *store.DB, svc *store.DesiredService)
		code  int
		want  string
	}{
		{"plain app", func(*testing.T, *store.DB, *store.DesiredService) {}, http.StatusOK, ""},
		{"inline files", func(_ *testing.T, _ *store.DB, svc *store.DesiredService) {
			svc.Files = []store.ServiceFile{{Path: "/etc/app.conf", Content: "x"}}
		}, http.StatusConflict, "inline files"},
		{"compose member", func(t *testing.T, db *store.DB, svc *store.DesiredService) {
			if err := db.SaveApp(context.Background(), store.App{ID: "stack", Name: "stack"}); err != nil {
				t.Fatal(err)
			}
			if err := db.UpdateServiceApp(context.Background(), "web", "stack"); err != nil {
				t.Fatal(err)
			}
			svc.AppID = "stack"
			if _, err := db.AddComposeRevision(context.Background(), store.ComposeRevision{AppID: "stack", Compose: "services: {}"}); err != nil {
				t.Fatal(err)
			}
		}, http.StatusConflict, "compose stack"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db := openTestDB(t)
			rt := NewRouter(discardLogger(), testBrand(), db)
			seedContainersApp(t, db, "")
			svc, err := db.GetDesiredService(context.Background(), "web")
			if err != nil {
				t.Fatal(err)
			}
			tc.setup(t, db, svc)
			if err := db.SaveDesiredService(context.Background(), *svc); err != nil {
				t.Fatal(err)
			}
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, loginTestSession(t, rt, db), http.MethodPut, "/api/v1/apps/web", readOnlyRootBody))
			if rec.Code != tc.code || !strings.Contains(rec.Body.String(), tc.want) {
				t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestConfigChangeEvent_ReadOnlyRootCarriesFromAndTo(t *testing.T) {
	t.Parallel()
	on := true
	ev, ok := configChangeEvent("web", store.DesiredService{}, store.DesiredService{Resources: &store.ServiceResources{ReadOnlyRootfs: &on}})
	if !ok || !strings.Contains(ev.Detail, "read_only_root inherit to true") {
		t.Fatalf("event = %+v", ev)
	}
}
