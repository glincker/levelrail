package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestAppSharesRoutes(t *testing.T) {
	rt, db := newTestRouter(t)
	assertRoutesRequireAuth(t, rt, []routeCase{
		{http.MethodGet, "/api/v1/apps/web/shares"},
		{http.MethodPut, "/api/v1/apps/web/shares"},
		{http.MethodPost, "/api/v1/apps/web/shares/check"},
	})
	cookie := loginTestSession(t, rt, db)
	seedWebAppForTest(t, db)
	send := func(method, target, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, target, body))
		return rec
	}
	created := send(http.MethodPost, "/api/v1/network-shares", `{"name":"nas","protocol":"nfs","host":"nas.lan","remote_path":"/export"}`)
	var share networkShareResource
	if err := json.NewDecoder(created.Body).Decode(&share); err != nil || created.Code != http.StatusCreated {
		t.Fatalf("create share: %d %v", created.Code, err)
	}

	for name, body := range map[string]string{
		"unknown share":     `{"mounts":[{"name":"a","share":"nope","container_path":"/a"}]}`,
		"relative path":     `{"mounts":[{"name":"a","share":"nas","container_path":"a"}]}`,
		"escaping subpath":  `{"mounts":[{"name":"a","share":"nas","container_path":"/a","subpath":"../x"}]}`,
		"duplicate path":    `{"mounts":[{"name":"a","share":"nas","container_path":"/a"},{"name":"b","share":"nas","container_path":"/a"}]}`,
		"database data dir": `{"mounts":[{"name":"a","share":"nas","container_path":"/var/lib/mysql"}]}`,
	} {
		if rec := send(http.MethodPut, "/api/v1/apps/web/shares", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, body = %s", name, rec.Code, rec.Body.String())
		}
	}

	rec := send(http.MethodPut, "/api/v1/apps/web/shares", `{"mounts":[{"name":"a","share":"nas","container_path":"/a"}]}`)
	var got appSharesResponse
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("attach: %d %v %s", rec.Code, err, rec.Body.String())
	}
	if len(got.Mounts) != 1 || got.Mounts[0].Share != "nas" || got.Mounts[0].Status != store.ShareMountPending {
		t.Fatalf("mounts = %+v", got.Mounts)
	}
	if rec := send(http.MethodPut, "/api/v1/apps/web/volumes", `{"volumes":[{"name":"d","container_path":"/a"}]}`); rec.Code != http.StatusBadRequest {
		t.Errorf("volume on a share path: status = %d", rec.Code)
	}
	if rec := send(http.MethodDelete, "/api/v1/network-shares/"+share.ID, ""); rec.Code != http.StatusConflict {
		t.Errorf("delete attached share: status = %d", rec.Code)
	}

	if err := db.DeleteDesiredService(context.Background(), "web"); err != nil {
		t.Fatalf("delete app: %v", err)
	}
	left, err := db.ListShareMountsByShare(context.Background(), share.ID)
	if err != nil || len(left) != 0 {
		t.Fatalf("mounts after app delete = %+v, %v", left, err)
	}
}
