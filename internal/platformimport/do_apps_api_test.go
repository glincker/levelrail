package platformimport

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDOAppsDiscover(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" || r.URL.Path != "/v2/apps" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"apps":[{"id":"a1","spec":{"name":"shop","domains":[{"domain":"Shop.example.com"}],
		"databases":[{"name":"db","engine":"PG","version":"16"}],
		"services":[{"name":"web","http_port":8080,"github":{"repo":"acme/shop","branch":"main"},
		"envs":[{"key":"MODE","value":"prod"},{"key":"API_KEY","type":"SECRET","value":"EV[1:abc]"}]}]}}],"links":{}}`))
	}))
	defer srv.Close()
	src, err := NewDOApps(srv.URL, "tok", ClientOptions{Policy: NetworkPolicy{AllowLoopback: true}})
	if err != nil {
		t.Fatal(err)
	}
	d, err := src.Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Apps) != 1 || len(d.Databases) != 1 {
		t.Fatalf("apps %d databases %d", len(d.Apps), len(d.Databases))
	}
	a := d.Apps[0]
	if a.Name != "shop" || a.GitURL != "https://github.com/acme/shop" || a.Port != 8080 || a.Domains[0] != "shop.example.com" {
		t.Fatalf("app = %+v", a)
	}
	for _, e := range a.Env {
		if e.Key == "API_KEY" && (e.Value != "" || !e.Secret) {
			t.Fatalf("secret value leaked: %+v", e)
		}
	}
}
