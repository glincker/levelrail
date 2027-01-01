package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRun_NodesDeleteForce(t *testing.T) {
	var query string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			query = r.URL.RawQuery
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	runCLIExpectOK(t, []string{"nodes", "delete", "nd_1", "--force", "--confirm", "nd_1", "--api-url", srv.URL})
	if query != "force=true" {
		t.Errorf("query = %q, want force=true", query)
	}
}
