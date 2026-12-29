package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestIncidentsCasePrintsDocument(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/incidents/i1/case" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"schema":"levelrail.eval-case/v1"}`))
	}))
	defer srv.Close()
	stdout, _ := runCLIExpectOK(t, []string{"incidents", "case", "i1", "--api-url", srv.URL})
	if !strings.Contains(stdout, "levelrail.eval-case/v1") {
		t.Fatalf("stdout = %q", stdout)
	}
}
