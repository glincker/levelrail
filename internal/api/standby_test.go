package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestControlPlaneStandbyRequiresRoot(t *testing.T) {
	rt := NewRouter(nil, testBrand(), openTestDB(t))
	assertRoutesRequireAuth(t, rt, []routeCase{
		{http.MethodGet, "/api/v1/system/control-plane-standby"},
		{http.MethodPut, "/api/v1/system/control-plane-standby"},
	})
}

func TestStandbyTargetGuards(t *testing.T) {
	rt, db := newTestRouterWithBackupSecrets(t, &fakeBackupSecretsSetter{})
	cookie := loginTestSession(t, rt, db)
	target := createTestBackupTarget(t, rt, cookie)
	if err := db.SaveBackupTarget(context.Background(), store.BackupTarget{ID: "bkt_builtin", Name: "own", Provider: store.ProviderBuiltin, Bucket: "own", CreatedAt: "now"}); err != nil {
		t.Fatal(err)
	}
	do := func(req *http.Request, want int) {
		t.Helper()
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s = %d, want %d, body = %s", req.Method, req.URL.Path, rec.Code, want, rec.Body.String())
		}
	}
	setting := "/api/v1/settings/runtime/cp_standby.target"
	do(authedRequest(t, cookie, http.MethodPut, setting, `{"value":"bkt_builtin"}`), http.StatusNotFound)
	do(authedRequest(t, cookie, http.MethodPut, setting, `{"value":"`+target.ID+`"}`), http.StatusOK)

	token := mintTokenBody(t, rt, cookie, `{"name":"ops","abilities":["read","write","write:sensitive"]}`).Token
	path := "/api/v1/backup-targets/" + target.ID
	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		req := httptest.NewRequest(method, path, strings.NewReader(`{"name":"x","provider":"aws","bucket":"other"}`))
		req.Header.Set("Authorization", "Bearer "+token)
		do(req, http.StatusForbidden)
	}
	do(authedRequest(t, cookie, http.MethodDelete, path, ""), http.StatusConflict)
}
