package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func deployFollowServer(t *testing.T, outcome string, waited *string) *httptest.Server {
	t.Helper()
	retried := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		switch {
		case strings.HasSuffix(path, "/retry"):
			retried = true
			_ = json.NewEncoder(w).Encode(map[string]string{"message": "queued"})
		case path == "/api/v1/builds/dep_old":
			_ = json.NewEncoder(w).Encode(apiclient.BuildResource{ID: "dep_old", App: "web"})
		case strings.HasSuffix(path, "/deploy-attempts"):
			list := []deployAttemptResource{{ID: "dep_old", Status: "failed"}}
			if retried {
				list = append([]deployAttemptResource{{ID: "dep_new", Status: "running"}}, list...)
			}
			_ = json.NewEncoder(w).Encode(list)
		case strings.HasSuffix(path, "/base-image/rebuild"), strings.HasSuffix(path, "/archive-source/deploy"):
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(map[string]string{"app": "web", "deploy_id": "dep_new", "version": "v1"})
		case strings.Contains(path, "/deploys/"):
			*waited = path[strings.LastIndex(path, "/")+1:]
			_ = json.NewEncoder(w).Encode(deployAttemptResource{ID: *waited, Outcome: outcome})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRun_DeployFollowWait(t *testing.T) {
	for _, args := range [][]string{
		{"builds", "retry", "dep_old"},
		{"apps", "base-image", "rebuild", "web"},
		{"apps", "archive-source", "deploy", "web"},
	} {
		for outcome, want := range map[string]int{apiclient.DeployOutcomeHealthy: exitOK, "failed": exitDeployNotHealthy} {
			var waited string
			srv := deployFollowServer(t, outcome, &waited)
			var stdout, stderr bytes.Buffer
			full := append(append([]string{}, args...), "--wait", "--token", "t", "--api-url", srv.URL)
			code := run("lr", full, &stdout, &stderr, envMap())
			if code != want || waited != "dep_new" {
				t.Fatalf("%v %s: exit %d, waited on %q, want %d on dep_new (stderr %q)", args, outcome, code, waited, want, stderr.String())
			}
			if want != exitOK && !strings.Contains(stderr.String(), "lr apps deploys logs web dep_new") {
				t.Errorf("%v: stderr lacks the logs command: %q", args, stderr.String())
			}
		}
	}
}
