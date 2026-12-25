package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRun_AppsRollbackWait(t *testing.T) {
	for _, tc := range []struct {
		outcome string
		want    int
	}{{"healthy", exitOK}, {"failed", exitDeployFailed}} {
		t.Run(tc.outcome, func(t *testing.T) {
			old := waitPollInterval
			waitPollInterval = 5 * time.Millisecond
			defer func() { waitPollInterval = old }()
			posted := false
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case r.Method == http.MethodPost:
					posted = true
					_ = json.NewEncoder(w).Encode(appResource{Name: "web", Image: "levelrail/web:old", Port: 3000})
				case strings.HasSuffix(r.URL.Path, "/deploy-attempts") && posted:
					_, _ = w.Write([]byte(`[{"id":"d2","status":"succeeded","outcome":"` + tc.outcome + `"},{"id":"d1","status":"succeeded","outcome":"healthy"}]`))
				case strings.HasSuffix(r.URL.Path, "/deploy-attempts"):
					_, _ = w.Write([]byte(`[{"id":"d1","status":"succeeded","outcome":"healthy"}]`))
				default:
					_, _ = w.Write([]byte(`[]`))
				}
			}))
			defer srv.Close()
			var stdout, stderr bytes.Buffer
			got := run("levelrail-cli-test", []string{"apps", "rollback", "web", "--image", "levelrail/web:old", "--wait", "--timeout", "5s", "--api-url", srv.URL, "--json"}, &stdout, &stderr, envMap())
			if got != tc.want {
				t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, tc.want, stdout.String(), stderr.String())
			}
		})
	}
}

func TestRun_AppsPreviewsCreateWaitJSON(t *testing.T) {
	old := waitPollInterval
	waitPollInterval = 5 * time.Millisecond
	defer func() { waitPollInterval = old }()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			_ = json.NewEncoder(w).Encode(previewEnvironmentResource{PRNumber: 7, PreviewAppID: "web-pr-7", Status: "deploying"})
			return
		}
		_ = json.NewEncoder(w).Encode([]previewEnvironmentResource{{PRNumber: 7, PreviewAppID: "web-pr-7", Status: "active", Domain: "pr-7.web.example.com"}})
	}))
	defer srv.Close()
	stdout, _ := runCLIExpectOK(t, []string{"apps", "previews", "create", "web", "--pr", "7", "--image", "img:1", "--wait", "--api-url", srv.URL, "--json"})
	if !strings.Contains(stdout, `"url": "https://pr-7.web.example.com"`) {
		t.Errorf("stdout = %q, want url", stdout)
	}
}

// A replayed idempotency key returns the first request's attempt and creates no newer one.
func TestRun_AppsDeployWaitFollowsReturnedDeployID(t *testing.T) {
	oldRollout, oldDeploy := waitPollInterval, deployWaitPoll
	waitPollInterval, deployWaitPoll = 5*time.Millisecond, 5*time.Millisecond
	defer func() { waitPollInterval, deployWaitPoll = oldRollout, oldDeploy }()
	const attempt = `{"id":"d1","status":"succeeded","outcome":"healthy","image":"levelrail/web:old"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost:
			_, _ = w.Write([]byte(`{"name":"web","image":"levelrail/web:old","port":3000,"deploy_id":"d1"}`))
		case strings.HasSuffix(r.URL.Path, "/deploy-attempts"):
			_, _ = w.Write([]byte("[" + attempt + "]"))
		case strings.HasSuffix(r.URL.Path, "/d1"):
			_, _ = w.Write([]byte(attempt))
		default:
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	defer srv.Close()
	for _, verb := range []string{"deploy", "rollback"} {
		t.Run(verb, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			got := run("levelrail-cli-test", []string{"apps", verb, "web", "--image", "levelrail/web:old", "--wait", "--timeout", "2s", "--api-url", srv.URL, "--json"}, &stdout, &stderr, envMap())
			if got != exitOK {
				t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitOK, stdout.String(), stderr.String())
			}
		})
	}
}
