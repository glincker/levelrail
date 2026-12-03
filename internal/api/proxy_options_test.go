package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestProxyOptions(t *testing.T) {
	rt, db := newTestRouter(t)
	if err := db.SaveDesiredService(t.Context(), store.DesiredService{Name: "web", Image: "web:v1", Port: 80, Domains: []string{"web.example.com"}}); err != nil {
		t.Fatal(err)
	}
	const path = "/api/v1/system/proxy-options"
	admin := loginTestSession(t, rt, db)
	assertRoutesRequireAuth(t, rt, []routeCase{{http.MethodGet, path}})
	get := func(query string, code int) proxyOptionsResource {
		t.Helper()
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, admin, http.MethodGet, path+query, ""))
		var res proxyOptionsResource
		if rec.Code != code || (code == http.StatusOK && json.Unmarshal(rec.Body.Bytes(), &res) != nil) {
			t.Fatalf("%s = %d %s", query, rec.Code, rec.Body)
		}
		return res
	}
	res := get("", http.StatusOK)
	if res.Current != "builtin" || len(res.Options) != 4 || !res.Options[0].Recommended || !res.Options[0].Selected || res.Switch != nil {
		t.Fatalf("options = %+v", res)
	}
	res = get("?use=nginx&app=web", http.StatusOK)
	if res.Switch == nil || !res.Switch.RestartRequired || res.Switch.Plan == nil || !strings.Contains(res.Switch.Plan.Snippet, "127.0.0.1:8088") {
		t.Fatalf("switch = %+v", res.Switch)
	}
	get("?use=haproxy", http.StatusBadRequest)
	get("?use=nginx&app=nope", http.StatusNotFound)
}
