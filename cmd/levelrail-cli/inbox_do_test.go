package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func actionServer(t *testing.T, routes map[string]string, seen *[]string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// An older server has no instance identity to verify.
		if r.URL.Path == "/api/v1/instance" {
			http.NotFound(w, r)
			return
		}
		key := r.Method + " " + r.URL.Path
		*seen = append(*seen, key)
		w.Header().Set("Content-Type", "application/json")
		body, ok := routes[key]
		if !ok {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":"the requester cannot approve this"}`))
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestInboxDo_Retry(t *testing.T) {
	var seen []string
	url := actionServer(t, map[string]string{
		"GET /api/v1/deploys/failed":    `[{"id":"d1","service_name":"web","image":"web:2"}]`,
		"GET /api/v1/apps/web":          `{"name":"web","image":"web:1"}`,
		"POST /api/v1/apps/web/deploys": `{"name":"web","image":"web:2","deploy_id":"d2"}`,
	}, &seen)

	code, _, errOut := runCLI("inbox", "do", "deploy:d1", "--api-url", url, "--token", "t")
	if code == exitOK || !strings.Contains(errOut, "web:1") || strings.Contains(strings.Join(seen, ","), "POST") {
		t.Fatalf("replacing without --yes: code %d err %q seen %v", code, errOut, seen)
	}
	code, out, errOut := runCLI("inbox", "do", "deploy:d1", "--yes", "--api-url", url, "--token", "t")
	if code != exitOK || !strings.Contains(out, "d2") {
		t.Fatalf("retry: code %d out %q err %q", code, out, errOut)
	}
	if code, _, _ = runCLI("inbox", "do", "deploy:gone", "--api-url", url, "--token", "t"); code == exitOK {
		t.Fatal("a stale id must be refused")
	}
}

func TestInboxDo_ApprovalRefusalShownAsIs(t *testing.T) {
	var seen []string
	url := actionServer(t, map[string]string{
		"GET /api/v1/deploy-approvals/a1": `{"id":"a1","service_name":"web","image":"web:2","action":"deploy","status":"pending"}`,
		"GET /api/v1/apps/web":            `{"name":"web","image":"web:1"}`,
	}, &seen)

	code, out, _ := runCLI("inbox", "do", "approval:a1", "--api-url", url, "--token", "t")
	if code != exitOK || !strings.Contains(out, "--approve") || strings.Contains(strings.Join(seen, ","), "POST") {
		t.Fatalf("no decision: code %d out %q seen %v", code, out, seen)
	}
	code, _, errOut := runCLI("inbox", "do", "approval:a1", "--approve", "--api-url", url, "--token", "t")
	if code == exitOK || !strings.Contains(errOut, "the requester cannot approve this") {
		t.Fatalf("refusal: code %d err %q", code, errOut)
	}
}

func TestInboxDo_YesDoesNotConfirmProtectedEnvironment(t *testing.T) {
	var confirms []bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/deploys/failed":
			_, _ = w.Write([]byte(`[{"id":"d1","service_name":"web","image":"web:2"}]`))
		case "GET /api/v1/apps/web":
			_, _ = w.Write([]byte(`{"name":"web","image":"web:1"}`))
		case "POST /api/v1/apps/web/deploys":
			var body struct {
				Confirm bool `json:"confirm"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			confirms = append(confirms, body.Confirm)
			if !body.Confirm {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"error":"environment \"production\" is protected; set confirm: true to proceed"}`))
				return
			}
			_, _ = w.Write([]byte(`{"name":"web","image":"web:2","deploy_id":"d2"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	code, _, errOut := runCLI("inbox", "do", "deploy:d1", "--yes", "--api-url", srv.URL, "--token", "t")
	if code == exitOK || len(confirms) != 1 || confirms[0] || !strings.Contains(errOut, "production") || !strings.Contains(errOut, "apps deploy web --image web:2 --confirm") {
		t.Fatalf("code %d, confirms %v, err %q", code, confirms, errOut)
	}
}
