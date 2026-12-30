package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func monitorsFake(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/monitors":
			_, _ = w.Write([]byte(`[{"id":"mon_1","name":"api","kind":"http","state":"up"},{"id":"mon_2","name":"dup","kind":"http"},{"id":"mon_3","name":"dup","kind":"http","enabled":false}]`))
		case "/api/v1/monitors/mon_2/results":
			_, _ = w.Write([]byte(`{"raw":[{"at":100,"ok":false,"reason":"status 500"}]}`))
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestMonitorsList_StateAndFailedReadIsNeverUp(t *testing.T) {
	srv := monitorsFake(t)
	stdout, _ := runCLIExpectOK(t, []string{"monitors", "list", "--api-url", srv.URL})
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	for i, want := range []string{"unknown", "down", "paused"} {
		if f := strings.Fields(lines[i+1]); f[3] != want {
			t.Errorf("row %d state = %q, want %q", i, f[3], want)
		}
	}
	if !strings.Contains(lines[2], "status 500") {
		t.Errorf("reason missing: %q", lines[2])
	}
}

func TestMonitorsPause_AmbiguousNameListsMatches(t *testing.T) {
	srv := monitorsFake(t)
	var out, errb strings.Builder
	code := run("levelrail-cli-test", []string{"monitors", "pause", "dup", "--api-url", srv.URL}, &out, &errb, envMap())
	if code != exitValidation || !strings.Contains(errb.String(), "mon_2") || !strings.Contains(errb.String(), "mon_3") {
		t.Errorf("code %d, stderr %s", code, errb.String())
	}
}
