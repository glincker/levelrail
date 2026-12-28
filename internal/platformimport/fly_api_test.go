package platformimport

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFlyDiscover(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/apps":
			_, _ = w.Write([]byte(`{"apps":[{"name":"api"}]}`))
		case "/apps/api/machines":
			_, _ = w.Write([]byte(`[{"config":{"image":"registry.fly.io/api:1","env":{"FLY_REGION":"ams","MODE":"x"},
			"services":[{"internal_port":8080}],"mounts":[{"name":"data","path":"/data","size_gb":1}]}}]`))
		case "/apps/api/secrets":
			_, _ = w.Write([]byte(`{"secrets":[{"name":"DATABASE_URL"}]}`))
		default:
			_, _ = w.Write([]byte(`{"certificates":[{"hostname":"api.example.com"}]}`))
		}
	}))
	defer srv.Close()
	src, err := NewFly(srv.URL, "tok", ClientOptions{Policy: NetworkPolicy{AllowLoopback: true}})
	if err != nil {
		t.Fatal(err)
	}
	d, err := src.Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	a := d.Apps[0]
	if a.Port != 8080 || len(a.Env) != 2 || !a.Env[1].Secret || a.Env[1].Value != "" || a.Domains[0] != "api.example.com" {
		t.Fatalf("app = %+v", a)
	}
}
