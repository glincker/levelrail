package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_AppsStatusCreateFailedShowsReasonAndNextStep(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/deploys"):
			_, _ = w.Write([]byte(`[{"Type":"Ready","Status":"False","Reason":"CreateFailed","Message":"port is already allocated"}]`))
		default:
			_, _ = w.Write([]byte(`{"name":"web"}`))
		}
	}))
	defer srv.Close()
	stdout, _ := runCLIExpectOK(t, []string{"apps", "status", "web", "--api-url", srv.URL})
	for _, want := range []string{"port is already allocated", "apps restart web"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout missing %q: %s", want, stdout)
		}
	}
}
