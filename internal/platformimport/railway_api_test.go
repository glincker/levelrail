package platformimport

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRailwayDiscover(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "variables(") {
			_, _ = w.Write([]byte(`{"data":{"variables":{"RAILWAY_X":"1","API_KEY":"zzz"}}}`))
			return
		}
		_, _ = w.Write([]byte(`{"data":{"projects":{"edges":[{"node":{"id":"p","name":"shop",
		"environments":{"edges":[{"node":{"id":"e","name":"production"}}]},
		"services":{"edges":[{"node":{"id":"s","name":"web","serviceInstances":{"edges":[{"node":{"environmentId":"e",
		"source":{"repo":"acme/web"},"domains":{"customDomains":[{"domain":"A.example.com","targetPort":3000}]}}}]}}}]}}}]}}}`))
	}))
	defer srv.Close()
	src, err := NewRailway(srv.URL, "tok", ClientOptions{Policy: NetworkPolicy{AllowLoopback: true}})
	if err != nil {
		t.Fatal(err)
	}
	d, err := src.Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	a := d.Apps[0]
	if a.GitURL != "https://github.com/acme/web" || a.Port != 3000 || len(a.Env) != 1 || !a.Env[0].Secret {
		t.Fatalf("app = %+v", a)
	}
}
