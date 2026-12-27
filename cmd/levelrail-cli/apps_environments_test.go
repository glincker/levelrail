package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_AppsEnvironmentsCreate(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody createEnvironmentRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(environmentResource{ID: "env_1", ProjectID: "proj_1", Name: gotBody.Name})
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "environments", "create", "proj_1", "--name", "staging", "--api-url", srv.URL})
	if gotMethod != http.MethodPost || gotPath != "/api/v1/projects/proj_1/environments" {
		t.Errorf("request = %s %s, want POST /api/v1/projects/proj_1/environments", gotMethod, gotPath)
	}
	if gotBody.Name != "staging" {
		t.Errorf("request body Name = %q, want staging", gotBody.Name)
	}
	if !strings.Contains(stdout, `environment "staging" created`) {
		t.Errorf("stdout = %q, want a creation confirmation", stdout)
	}
}

func TestRun_AppsEnvironmentsCreate_Protected(t *testing.T) {
	var gotBody createEnvironmentRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(environmentResource{ID: "env_1", ProjectID: "proj_1", Name: gotBody.Name, Protected: gotBody.Protected})
	}))
	defer srv.Close()

	runCLIExpectOK(t, []string{"apps", "environments", "create", "proj_1", "--name", "production", "--protected", "--api-url", srv.URL})
	if !gotBody.Protected {
		t.Errorf("request body Protected = false, want true")
	}
}

func TestRun_AppsEnvironmentsUpdate(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody updateEnvironmentRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(environmentResource{ID: "env_1", Name: "production", Protected: gotBody.Protected})
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "environments", "update", "env_1", "--protected", "--api-url", srv.URL})
	if gotMethod != http.MethodPatch || gotPath != "/api/v1/environments/env_1" {
		t.Errorf("request = %s %s, want PATCH /api/v1/environments/env_1", gotMethod, gotPath)
	}
	if !gotBody.Protected {
		t.Errorf("request body Protected = false, want true")
	}
	if !strings.Contains(stdout, `environment "production" is now protected`) {
		t.Errorf("stdout = %q, want a protected confirmation", stdout)
	}
}

func TestRun_AppsEnvironmentsUpdate_Unprotect(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var gotBody updateEnvironmentRequest
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(environmentResource{ID: "env_1", Name: "production", Protected: gotBody.Protected})
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "environments", "update", "env_1", "--protected=false", "--api-url", srv.URL})
	if !strings.Contains(stdout, `environment "production" is now unprotected`) {
		t.Errorf("stdout = %q, want an unprotected confirmation", stdout)
	}
}

func TestRun_AppsEnvironmentsCreate_MissingName(t *testing.T) {
	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"apps", "environments", "create", "proj_1"}, &stdout, &stderr, envMap())
	if got != exitValidation {
		t.Fatalf("exit = %d, want %d (stderr=%q)", got, exitValidation, stderr.String())
	}
	if !strings.Contains(stderr.String(), "--name is required") {
		t.Errorf("stderr = %q, want a missing --name error", stderr.String())
	}
}

func TestRun_AppsEnvironmentsCreate_MissingProjectID(t *testing.T) {
	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"apps", "environments", "create", "--name", "staging"}, &stdout, &stderr, envMap())
	if got != exitUsage {
		t.Fatalf("exit = %d, want %d (stderr=%q)", got, exitUsage, stderr.String())
	}
	if !strings.Contains(stderr.String(), "requires exactly one") {
		t.Errorf("stderr = %q, want a missing project id usage error", stderr.String())
	}
}

func TestRun_AppsEnvironmentsList(t *testing.T) {
	var gotPath string
	srv := newListEchoServer(t, &gotPath, []environmentResource{
		{ID: "env_1", ProjectID: "proj_1", Name: "staging", CreatedAt: "2026-08-16T00:00:00Z"},
	})
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "environments", "list", "proj_1", "--api-url", srv.URL})
	if gotPath != "/api/v1/projects/proj_1/environments" {
		t.Errorf("path = %q, want /api/v1/projects/proj_1/environments", gotPath)
	}
	if !strings.Contains(stdout, "env_1") {
		t.Errorf("stdout = %q, want the environment id listed", stdout)
	}
}

func TestRun_AppsEnvironmentsListEmptyShowsNextCommand(t *testing.T) {
	srv, _ := newRecordingServer(t, `[]`)
	stdout, _ := runCLIExpectOK(t, []string{"apps", "environments", "list", "proj_1", "--api-url", srv.URL})
	if !strings.Contains(stdout, "apps environments create proj_1 --name staging") {
		t.Errorf("stdout = %q", stdout)
	}
	stdout, _ = runCLIExpectOK(t, []string{"apps", "environments", "list", "proj_1", "--json", "--api-url", srv.URL})
	if strings.TrimSpace(stdout) != "[]" {
		t.Errorf("json = %q", stdout)
	}
}

func TestRun_AppsEnvironmentsDelete(t *testing.T) {
	srv, gotPath, gotMethod := newNoContentEchoServer(t)
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "environments", "delete", "env_1", "--api-url", srv.URL})
	if *gotMethod != http.MethodDelete || *gotPath != "/api/v1/environments/env_1" {
		t.Errorf("request = %s %s, want DELETE /api/v1/environments/env_1", *gotMethod, *gotPath)
	}
	if !strings.Contains(stdout, `environment "env_1" deleted`) {
		t.Errorf("stdout = %q, want a deletion confirmation", stdout)
	}
}

func TestRun_AppsEnvironmentsEnvGet(t *testing.T) {
	testEnvGet(t, []string{"apps", "environments"}, "env_1", "/api/v1/environments/env_1")
}

func TestRun_AppsEnvironmentsEnvGet_NoneSet(t *testing.T) {
	testEnvGetNoneSet(t, []string{"apps", "environments"}, "env_1")
}

func TestRun_AppsEnvironmentsEnvSet(t *testing.T) {
	testEnvSet(t, []string{"apps", "environments"}, "env_1", "/api/v1/environments/env_1", "environment")
}

func TestRun_AppsEnvironmentsEnvSet_NoVars_ClearsAll(t *testing.T) {
	testEnvSetClearsAll(t, []string{"apps", "environments"}, "env_1", "environment")
}

func TestRun_AppsEnvironmentsEnvDiff(t *testing.T) {
	var gotMethod, gotPath, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotQuery = r.Method, r.URL.Path, r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(environmentCompareResource{
			ProjectID: "proj_1",
			A:         environmentCompareSide{Environment: environmentResource{ID: "env_a", Name: "staging"}},
			B:         environmentCompareSide{Environment: environmentResource{ID: "env_b", Name: "production"}},
			Diff: []environmentEnvDiffEntry{
				{Key: "DEBUG", Status: "only_in_a", A: "true"},
				{Key: "API_KEY", Secret: true, Status: "masked"},
			},
			Note: "test note",
		})
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "environments", "env-diff", "proj_1", "env_a", "env_b", "--api-url", srv.URL})
	if gotMethod != http.MethodGet || gotPath != "/api/v1/projects/proj_1/environments/compare" {
		t.Errorf("request = %s %s, want GET /api/v1/projects/proj_1/environments/compare", gotMethod, gotPath)
	}
	if gotQuery != "a=env_a&b=env_b" {
		t.Errorf("query = %q, want a=env_a&b=env_b", gotQuery)
	}
	if !strings.Contains(stdout, "DEBUG") || !strings.Contains(stdout, "only in a") {
		t.Errorf("stdout = %q, want the DEBUG diff row", stdout)
	}
	if !strings.Contains(stdout, "(secret)") {
		t.Errorf("stdout = %q, want the secret key masked, never a real value", stdout)
	}
}

func TestRun_AppsEnvironmentsEnvDiff_MissingArgs(t *testing.T) {
	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"apps", "environments", "env-diff", "proj_1", "env_a"}, &stdout, &stderr, envMap())
	if got != exitUsage {
		t.Fatalf("exit = %d, want %d", got, exitUsage)
	}
	if !strings.Contains(stderr.String(), "env-diff requires") {
		t.Errorf("stderr = %q, want a requires-arguments usage error", stderr.String())
	}
}

func TestRun_AppsEnvironments_Help(t *testing.T) {
	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"apps", "environments", "-h"}, &stdout, &stderr, envMap())
	if got != exitOK {
		t.Fatalf("exit = %d, want %d", got, exitOK)
	}
	if !strings.Contains(stdout.String(), "apps environments") {
		t.Errorf("stdout = %q, want usage text", stdout.String())
	}
}

func TestRun_AppsEnvironments_UnknownVerb(t *testing.T) {
	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"apps", "environments", "frobnicate"}, &stdout, &stderr, envMap())
	if got != exitUsage {
		t.Fatalf("exit = %d, want %d", got, exitUsage)
	}
	if !strings.Contains(stderr.String(), "unknown apps environments subcommand") {
		t.Errorf("stderr = %q, want an unknown-subcommand error", stderr.String())
	}
}
