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

func TestRun_AppsCanary(t *testing.T) {
	var gotMethod, gotPath, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		var b bytes.Buffer
		_, _ = b.ReadFrom(r.Body)
		gotBody = b.String()
		_ = json.NewEncoder(w).Encode(canaryResource{Active: true, Image: "nginx:2", Weight: 25})
	}))
	t.Cleanup(srv.Close)

	for _, tc := range []struct {
		args               []string
		method, path, body string
	}{
		{[]string{"start", "web", "--image", "nginx:2", "--weight", "25"}, http.MethodPost, "/api/v1/apps/web/canary", `{"image":"nginx:2","weight":25}`},
		{[]string{"start", "web", "--image", "nginx:2", "--stages", "10,50,100", "--interval", "2m"}, http.MethodPost, "/api/v1/apps/web/canary", `{"image":"nginx:2","stages":[10,50,100],"interval":"2m"}`},
		{[]string{"start", "web", "--image", "nginx:2", "--steps", "10:5m,50:manual,100"}, http.MethodPost, "/api/v1/apps/web/canary", `{"image":"nginx:2","steps":[{"weight":10,"pause":"5m"},{"weight":50,"pause":"manual"},{"weight":100}]}`},
		{[]string{"start", "web", "--ref", "main", "--stages", "10,50"}, http.MethodPost, "/api/v1/apps/web/canary", `{"ref":"main","stages":[10,50]}`},
		{[]string{"promote", "web", "--step"}, http.MethodPost, "/api/v1/apps/web/canary/promote", ""},
		{[]string{"weight", "web", "--weight", "0"}, http.MethodPut, "/api/v1/apps/web/canary", `{"weight":0}`},
		{[]string{"status", "web"}, http.MethodGet, "/api/v1/apps/web/canary", ""},
		{[]string{"promote", "web"}, http.MethodPost, "/api/v1/apps/web/canary/promote", ""},
		{[]string{"abort", "web"}, http.MethodDelete, "/api/v1/apps/web/canary", ""},
	} {
		var stdout, stderr bytes.Buffer
		args := append([]string{"apps", "canary"}, tc.args...)
		args = append(args, "--token", "t", "--api-url", srv.URL)
		if got := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); got != exitOK {
			t.Fatalf("%v: exit = %d (stderr=%q)", tc.args, got, stderr.String())
		}
		if gotMethod != tc.method || gotPath != tc.path || strings.TrimSpace(gotBody) != tc.body {
			t.Errorf("%v: %s %s %q, want %s %s %q", tc.args, gotMethod, gotPath, gotBody, tc.method, tc.path, tc.body)
		}
	}
}

func TestRun_AppsCanary_StartNeedsImage(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if got := run("levelrail-cli-test", []string{"apps", "canary", "start", "web", "--token", "t", "--api-url", "http://x"}, &stdout, &stderr, envMap()); got != exitUsage {
		t.Fatalf("exit = %d, want usage", got)
	}
}

func TestParseCanarySteps(t *testing.T) {
	got, err := parseCanarySteps("10:5m, 50:manual,100")
	if err != nil || len(got) != 3 || got[0].Pause != "5m" || got[1].Pause != "manual" || got[2].Weight != 100 || got[2].Pause != "" {
		t.Fatalf("parseCanarySteps = %+v, %v", got, err)
	}
	if got, err := parseCanarySteps(" "); got != nil || err != nil {
		t.Fatalf("blank = %v, %v", got, err)
	}
	if _, err := parseCanarySteps("ten:5m"); err == nil {
		t.Fatal("non numeric weight accepted")
	}
	var stdout, stderr bytes.Buffer
	args := []string{"apps", "canary", "start", "web", "--image", "x", "--steps", "x:1m", "--token", "t", "--api-url", "http://x"}
	if got := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); got != exitUsage {
		t.Fatalf("bad --steps exit = %d, want usage", got)
	}
}

func TestRun_AppsCanary_ServiceOfARepository(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		_ = json.NewEncoder(w).Encode(canaryResource{Services: []apiclient.CanaryService{
			{Name: "shop-web", Service: "web", FromGit: true, Active: true},
			{Name: "shop-api", Service: "api", FromGit: true},
		}})
	}))
	t.Cleanup(srv.Close)
	exec := func(args ...string) (int, string, string) {
		calls = nil
		var stdout, stderr bytes.Buffer
		code := run("levelrail-cli-test", append(append([]string{"apps", "canary"}, args...), "--token", "t", "--api-url", srv.URL), &stdout, &stderr, envMap())
		return code, stdout.String(), stderr.String()
	}

	if code, _, errOut := exec("start", "shop-web", "--service", "api", "--ref", "main"); code != exitOK {
		t.Fatalf("exit = %d (%s)", code, errOut)
	}
	if got := strings.Join(calls, ", "); got != "GET /api/v1/apps/shop-web/canary, POST /api/v1/apps/shop-api/canary" {
		t.Fatalf("calls = %s", got)
	}
	if code, _, errOut := exec("abort", "shop-web", "--service", "nope"); code == exitOK || !strings.Contains(errOut, "web, api") || len(calls) != 1 {
		t.Fatalf("unknown service: exit = %d, calls = %v, stderr = %q", code, calls, errOut)
	}
	if _, out, _ := exec("status", "shop-web"); !strings.Contains(out, "web (shop-web): canary running") || !strings.Contains(out, "api (shop-api): builds from git") {
		t.Fatalf("status = %q", out)
	}
}
