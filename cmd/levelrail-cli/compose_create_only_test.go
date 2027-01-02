package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_Templates_Deploy_NameTaken(t *testing.T) {
	deploys, stored := 0, ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if !strings.HasSuffix(r.URL.Path, "/compose") {
			_ = json.NewEncoder(w).Encode(serviceTemplateDetail{ID: "postgres", Compose: "services:\n  db:\n    image: postgres\n"})
			return
		}
		deploys++
		if r.URL.Query().Get("create_only") == "true" && stored != "" {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":"name is not available"}`))
			return
		}
		stored += r.URL.Query().Get("template")
		_ = json.NewEncoder(w).Encode(composeDeployResult{AppID: "postgres"})
	}))
	defer srv.Close()
	args := []string{"templates", "deploy", "postgres", "--api-url", srv.URL}

	runCLIExpectOK(t, args)
	stderr := runCLIExpectAPIError(t, args)

	if !strings.Contains(stderr, "already taken") || !strings.Contains(stderr, "apps deploy-compose postgres") {
		t.Errorf("stderr = %q, want the name-taken guidance", stderr)
	}
	if deploys != 2 || stored != "postgres" {
		t.Errorf("deploys = %d, stored = %q, want the app left unchanged", deploys, stored)
	}
}

func TestRun_ComposePlanCreatesSendCreateOnly(t *testing.T) {
	const plan = `{"suggested_name":"stack","deploy":"compose","compose_yaml":"services:\n  web:\n    image: nginx:1\n","services":[{"name":"web","image":"nginx:1"}]}`
	for name, args := range map[string][]string{
		"import":        {"import", "nginx:1", "--deploy"},
		"apps from-run": {"apps", "from-run", "--create", "--yes", "docker run nginx:1"},
	} {
		t.Run(name, func(t *testing.T) {
			var sent []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if strings.HasSuffix(r.URL.Path, "/compose") {
					sent = append(sent, r.URL.Query().Get("create_only"))
					_ = json.NewEncoder(w).Encode(composeDeployResult{AppID: "stack"})
					return
				}
				_, _ = w.Write([]byte(plan))
			}))
			defer srv.Close()

			runCLIExpectOK(t, append(args, "--api-url", srv.URL))

			if len(sent) != 1 || sent[0] != "true" {
				t.Errorf("create_only sent = %q, want one true", sent)
			}
		})
	}
}
