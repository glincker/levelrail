package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRun_AppsSecretsList(t *testing.T) {
	var gotPath, gotMethod string
	staleUpdatedAt := time.Now().Add(-120 * 24 * time.Hour).UTC().Format(time.RFC3339)
	freshUpdatedAt := time.Now().Add(-2 * time.Hour).UTC().Format(time.RFC3339)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotMethod = r.URL.Path, r.Method
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]secretKeyResource{
			{Key: "API_KEY", Locked: true, UpdatedAt: staleUpdatedAt, Stale: true},
			{Key: "DB_PASSWORD", Locked: false, UpdatedAt: freshUpdatedAt, Stale: false},
		})
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "secrets", "list", "web", "--api-url", srv.URL})
	if gotMethod != http.MethodGet || gotPath != "/api/v1/apps/web/secrets" {
		t.Errorf("request = %s %s, want GET /api/v1/apps/web/secrets", gotMethod, gotPath)
	}
	if !strings.Contains(stdout, "API_KEY") || !strings.Contains(stdout, "DB_PASSWORD") {
		t.Errorf("stdout = %q, want both secret keys listed", stdout)
	}
	if strings.Contains(stdout, "secret-value") {
		t.Errorf("stdout = %q, must never contain a secret value", stdout)
	}
	if !strings.Contains(stdout, "AGE") || !strings.Contains(stdout, "STALE") {
		t.Errorf("stdout = %q, want AGE and STALE columns in the header", stdout)
	}
	if !strings.Contains(stdout, "months ago") {
		t.Errorf("stdout = %q, want the stale key's age rendered", stdout)
	}
}

func TestRun_AppsSecretsList_JSON(t *testing.T) {
	staleUpdatedAt := time.Now().Add(-120 * 24 * time.Hour).UTC().Format(time.RFC3339)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]secretKeyResource{
			{Key: "API_KEY", Locked: true, UpdatedAt: staleUpdatedAt, Stale: true},
		})
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "secrets", "list", "web", "--json", "--api-url", srv.URL})

	var got []secretKeyResource
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("json.Unmarshal(%q): %v", stdout, err)
	}
	if len(got) != 1 || got[0].UpdatedAt != staleUpdatedAt || !got[0].Stale {
		t.Errorf("got %+v, want a single stale API_KEY with UpdatedAt %q", got, staleUpdatedAt)
	}
}

func TestRun_AppsSecretsList_Empty(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]secretKeyResource{})
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "secrets", "list", "web", "--api-url", srv.URL})
	if !strings.Contains(stdout, "no secrets set") {
		t.Errorf("stdout = %q, want the empty-state message", stdout)
	}
}

// servePendingChanges answers the follow-up pending-changes lookup a config
// write makes, reporting whether it handled the request.
func servePendingChanges(w http.ResponseWriter, r *http.Request, pending bool) bool {
	if !strings.HasSuffix(r.URL.Path, "/pending-changes") {
		return false
	}
	w.Header().Set("Content-Type", "application/json")
	if pending {
		_, _ = w.Write([]byte(`{"pending":true,"changes":[{"kind":"secret","keys":["API_KEY"],"since":"2026-09-25T00:00:00Z"}],"apply_action":"restart"}`))
		return true
	}
	_, _ = w.Write([]byte(`{"pending":false,"changes":[],"apply_action":"restart"}`))
	return true
}

func TestRun_AppsSecretsSet_PendingHintAndApply(t *testing.T) {
	for _, apply := range []bool{false, true} {
		var applied bool
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case servePendingChanges(w, r, true):
			case strings.HasSuffix(r.URL.Path, "/apply-pending"):
				applied = true
				w.WriteHeader(http.StatusAccepted)
				_, _ = w.Write([]byte(`{}`))
			default:
				w.WriteHeader(http.StatusNoContent)
			}
		}))
		args := []string{"apps", "secrets", "set", "web", "API_KEY", "v", "--api-url", srv.URL}
		if apply {
			args = append(args, "--apply")
		}
		stdout, _ := runCLIExpectOK(t, args)
		srv.Close()
		if apply {
			if !applied || !strings.Contains(stdout, "restarting it") {
				t.Errorf("--apply: applied=%v stdout=%q", applied, stdout)
			}
			continue
		}
		if applied || !strings.Contains(stdout, "1 changes pending") || !strings.Contains(stdout, "apps apply web (or pass --apply)") {
			t.Errorf("hint: applied=%v stdout=%q", applied, stdout)
		}
	}
}

func TestRun_AppsSecretsDelete_ApplyDeniedFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case servePendingChanges(w, r, true):
		case strings.HasSuffix(r.URL.Path, "/apply-pending"):
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":"forbidden"}`))
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer srv.Close()
	stderr := runCLIExpectAPIError(t, []string{"apps", "secrets", "delete", "web", "API_KEY", "--apply", "--api-url", srv.URL})
	if !strings.Contains(stderr, "could not apply pending changes") {
		t.Errorf("stderr = %q", stderr)
	}
}

func TestRun_AppsSecretsDelete(t *testing.T) {
	var gotMethod, gotURI string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if servePendingChanges(w, r, false) {
			return
		}
		gotMethod, gotURI = r.Method, r.URL.RequestURI()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	stdout, _ := runCLIExpectOK(t, []string{"apps", "secrets", "delete", "web", "API_KEY", "--force", "--api-url", srv.URL})
	if gotMethod != http.MethodDelete || gotURI != "/api/v1/apps/web/secrets/API_KEY?force=true" {
		t.Errorf("request = %s %s", gotMethod, gotURI)
	}
	if !strings.Contains(stdout, `secret "API_KEY" deleted for app "web"`) {
		t.Errorf("stdout = %q", stdout)
	}
}

// serveAppEnvVersion answers the GET app read a secret set makes for env_version, reporting whether it handled the request.
func serveAppEnvVersion(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodGet || r.URL.Path != "/api/v1/apps/web" {
		return false
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"name":"web","image":"x:1","port":80,"env_version":4}`))
	return true
}

func TestRun_AppsSecretsSet(t *testing.T) {
	var gotPath, gotMethod string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if servePendingChanges(w, r, false) || serveAppEnvVersion(w, r) {
			return
		}
		gotPath, gotMethod = r.URL.Path, r.Method
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"app":"web","changed":true,"env_version":5,"plan":[{"key":"API_KEY","action":"secret_set"}]}`))
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "secrets", "set", "web", "API_KEY", "s3cr3t", "--api-url", srv.URL})
	if gotMethod != http.MethodPost || gotPath != "/api/v1/apps/web/env/apply" {
		t.Errorf("request = %s %s, want POST /api/v1/apps/web/env/apply", gotMethod, gotPath)
	}
	secretSet, _ := gotBody["secret_set"].(map[string]any)
	if secretSet["API_KEY"] != "s3cr3t" || len(secretSet) != 1 {
		t.Errorf("secret_set = %v, want only API_KEY=s3cr3t", gotBody["secret_set"])
	}
	if gotBody["expected_version"] != float64(4) {
		t.Errorf("expected_version = %v, want 4 from the app read", gotBody["expected_version"])
	}
	if v, present := gotBody["overwrite_locked"]; present && v != false {
		t.Errorf("body overwrite_locked = %v, want false or absent by default", v)
	}
	if !strings.Contains(stdout, `secret "API_KEY" set for app "web"`) {
		t.Errorf("stdout = %q, want a set confirmation", stdout)
	}
}

func TestRun_AppsSecretsSet_Force(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if serveAppEnvVersion(w, r) {
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"app":"web","changed":true,"env_version":5,"plan":[]}`))
	}))
	defer srv.Close()

	runCLIExpectOK(t, []string{"apps", "secrets", "set", "web", "API_KEY", "s3cr3t", "--force", "--api-url", srv.URL})
	if gotBody["overwrite_locked"] != true {
		t.Errorf("body overwrite_locked = %v, want true with --force", gotBody["overwrite_locked"])
	}
}

func TestRun_AppsSecretsSet_Locked(t *testing.T) {
	srv := newJSONErrorServer(t, http.StatusConflict, `{"error":"secret is locked, set overwrite_locked to overwrite"}`)

	stderr := runCLIExpectAPIError(t, []string{"apps", "secrets", "set", "web", "API_KEY", "s3cr3t", "--api-url", srv.URL})
	if !strings.Contains(stderr, "locked") {
		t.Errorf("stderr = %q, want the server's locked-conflict message", stderr)
	}
}

func TestRun_AppsSecretsSet_MissingArgs(t *testing.T) {
	var stdout, stderr strings.Builder
	got := run("levelrail-cli-test", []string{"apps", "secrets", "set", "web", "API_KEY"}, &stdout, &stderr, envMap())
	if got != exitUsage {
		t.Fatalf("exit = %d, want %d", got, exitUsage)
	}
	if !strings.Contains(stderr.String(), "requires") {
		t.Errorf("stderr = %q, want a missing-args usage error", stderr.String())
	}
}

func TestRun_AppsSecretsLock(t *testing.T) {
	var gotPath, gotMethod string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotMethod = r.URL.Path, r.Method
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "secrets", "lock", "web", "API_KEY", "--api-url", srv.URL})
	if gotMethod != http.MethodPost || gotPath != "/api/v1/apps/web/secrets/API_KEY/lock" {
		t.Errorf("request = %s %s, want POST /api/v1/apps/web/secrets/API_KEY/lock", gotMethod, gotPath)
	}
	if gotBody["locked"] != true {
		t.Errorf("body locked = %v, want true by default", gotBody["locked"])
	}
	if !strings.Contains(stdout, `secret "API_KEY" on app "web" locked`) {
		t.Errorf("stdout = %q, want a locked confirmation", stdout)
	}
}

func TestRun_AppsSecretsLock_Unlock(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "secrets", "lock", "web", "API_KEY", "--locked=false", "--api-url", srv.URL})
	if gotBody["locked"] != false {
		t.Errorf("body locked = %v, want false with --locked=false", gotBody["locked"])
	}
	if !strings.Contains(stdout, `unlocked`) {
		t.Errorf("stdout = %q, want an unlocked confirmation", stdout)
	}
}

func TestRun_AppsSecretsSet_EnvFile(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, "app.env")
	content := "# a comment\n\nAPI_KEY=s3cr3t\nexport DB_PASSWORD='p@ss'\nQUOTED=\"has spaces\"\n"
	if err := os.WriteFile(envPath, []byte(content), 0o600); err != nil {
		t.Fatalf("write env file: %v", err)
	}

	got := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if servePendingChanges(w, r, false) || serveAppEnvVersion(w, r) {
			return
		}
		var body struct {
			SecretSet map[string]string `json:"secret_set"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		for k, v := range body.SecretSet {
			got[k] = v
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"app":"web","changed":true,"env_version":5,"plan":[]}`))
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "secrets", "set", "web", "--env-file", envPath, "--api-url", srv.URL})

	want := map[string]string{
		"API_KEY":     "s3cr3t",
		"DB_PASSWORD": "p@ss",
		"QUOTED":      "has spaces",
	}
	if len(got) != len(want) {
		t.Fatalf("got secret_set %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("secret %s value = %q, want %q", k, got[k], v)
		}
	}
	if !strings.Contains(stdout, `secret "API_KEY" set for app "web"`) {
		t.Errorf("stdout missing API_KEY confirmation: %q", stdout)
	}
	if strings.Contains(stdout, "s3cr3t") || strings.Contains(stdout, "p@ss") || strings.Contains(stdout, "has spaces") {
		t.Errorf("stdout must never contain a secret value: %q", stdout)
	}
}

func TestRun_AppsSecretsSet_EnvFile_MalformedLines(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, "app.env")
	content := "GOOD=value\nno-equals-sign-here\n=no-key-here\nANOTHER=ok\n"
	if err := os.WriteFile(envPath, []byte(content), 0o600); err != nil {
		t.Fatalf("write env file: %v", err)
	}

	var gotKeys []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if servePendingChanges(w, r, false) || serveAppEnvVersion(w, r) {
			return
		}
		var body struct {
			SecretSet map[string]string `json:"secret_set"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		for k := range body.SecretSet {
			gotKeys = append(gotKeys, k)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"app":"web","changed":true,"env_version":5,"plan":[]}`))
	}))
	defer srv.Close()

	runCLIExpectOK(t, []string{"apps", "secrets", "set", "web", "--env-file", envPath, "--api-url", srv.URL})

	want := []string{"GOOD", "ANOTHER"}
	if len(gotKeys) != len(want) {
		t.Fatalf("got keys %v, want %v", gotKeys, want)
	}
	for i, k := range want {
		if gotKeys[i] != k {
			t.Errorf("key[%d] = %q, want %q", i, gotKeys[i], k)
		}
	}
}

func TestRun_AppsSecretsSet_EnvFile_MissingFile(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist.env")
	stderr := runCLIExpectValidationError(t, []string{"apps", "secrets", "set", "web", "--env-file", missing})
	if !strings.Contains(stderr, missing) {
		t.Errorf("stderr = %q, want the missing file path", stderr)
	}
}

func TestRun_AppsSecretsSet_EnvFile_EmptyFile(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, "empty.env")
	if err := os.WriteFile(envPath, []byte("# only comments\n\n"), 0o600); err != nil {
		t.Fatalf("write env file: %v", err)
	}

	stdout, _ := runCLIExpectOK(t, []string{"apps", "secrets", "set", "web", "--env-file", envPath})
	if !strings.Contains(stdout, "nothing set") {
		t.Errorf("stdout = %q, want a nothing-set message", stdout)
	}
}

func TestRun_AppsSecretsSet_EnvFile_MissingAppName(t *testing.T) {
	var stdout, stderr strings.Builder
	got := run("levelrail-cli-test", []string{"apps", "secrets", "set", "--env-file", "app.env"}, &stdout, &stderr, envMap())
	if got != exitUsage {
		t.Fatalf("exit = %d, want %d", got, exitUsage)
	}
	if !strings.Contains(stderr.String(), "requires") {
		t.Errorf("stderr = %q, want a missing-args usage error", stderr.String())
	}
}

func TestParseEnvFileBytes(t *testing.T) {
	input := "# comment\n\nexport FOO=bar\nDOUBLE=\"quoted value\"\nSINGLE='quoted value'\nUNQUOTED=plain\nno-equals\n=no-key\nSPACED = trimmed \n"
	got := parseEnvFileBytes([]byte(input))

	want := []envFileEntry{
		{Key: "FOO", Value: "bar"},
		{Key: "DOUBLE", Value: "quoted value"},
		{Key: "SINGLE", Value: "quoted value"},
		{Key: "UNQUOTED", Value: "plain"},
		{Key: "SPACED", Value: "trimmed"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d entries, want %d: %+v", len(got), len(want), got)
	}
	for i, e := range want {
		if got[i] != e {
			t.Errorf("entry[%d] = %+v, want %+v", i, got[i], e)
		}
	}
}

func TestRun_AppsSecrets_UnknownSubcommand(t *testing.T) {
	var stdout, stderr strings.Builder
	got := run("levelrail-cli-test", []string{"apps", "secrets", "bogus"}, &stdout, &stderr, envMap())
	if got != exitUsage {
		t.Fatalf("exit = %d, want %d", got, exitUsage)
	}
	if !strings.Contains(stderr.String(), "unknown apps secrets subcommand") {
		t.Errorf("stderr = %q, want an unknown-subcommand error", stderr.String())
	}
}

func TestRun_AppsSecrets_Help(t *testing.T) {
	stdout, _ := runCLIExpectOK(t, []string{"apps", "secrets", "-h"})
	if !strings.Contains(stdout, "apps secrets") {
		t.Errorf("stdout = %q, want usage text", stdout)
	}
}

func TestRun_AppsSecretsSet_BuildTime(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if servePendingChanges(w, r, false) {
			return
		}
		gotBody = nil
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	runCLIExpectOK(t, []string{"apps", "secrets", "set", "web", "NPM_TOKEN", "v", "--api-url", srv.URL})
	if _, present := gotBody["build_time"]; present {
		t.Errorf("build_time sent without --build-time: %v", gotBody)
	}
	runCLIExpectOK(t, []string{"apps", "secrets", "set", "web", "NPM_TOKEN", "v", "--build-time", "--api-url", srv.URL})
	if gotBody["build_time"] != true {
		t.Errorf("build_time = %v, want true with --build-time", gotBody["build_time"])
	}
}

func TestRun_AppsSecretsBuildTime(t *testing.T) {
	var gotPath, gotMethod string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotMethod = r.URL.Path, r.Method
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "secrets", "build-time", "web", "NPM_TOKEN", "--api-url", srv.URL})
	if gotMethod != http.MethodPost || gotPath != "/api/v1/apps/web/secrets/NPM_TOKEN/build-time" || gotBody["build_time"] != true {
		t.Errorf("request = %s %s %v", gotMethod, gotPath, gotBody)
	}
	if !strings.Contains(stdout, "enabled for build use") {
		t.Errorf("stdout = %q", stdout)
	}
	runCLIExpectOK(t, []string{"apps", "secrets", "build-time", "web", "NPM_TOKEN", "--enabled=false", "--api-url", srv.URL})
	if gotBody["build_time"] != false {
		t.Errorf("build_time = %v, want false", gotBody["build_time"])
	}
}

// brokerSecretServer fakes the secret and broker endpoints; routeStatus is what saving the route returns.
type brokerSecretServer struct {
	existing    bool
	heldRoute   bool
	routeStatus int
	secretPuts  []map[string]any
	deletes     int
}

func (b *brokerSecretServer) start(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case servePendingChanges(w, r, false):
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/secrets"):
			if b.existing {
				_, _ = w.Write([]byte(`[{"key":"OPENAI_API_KEY","locked":false}]`))
				return
			}
			_, _ = w.Write([]byte(`[]`))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/credential-brokers"):
			if b.heldRoute {
				_, _ = w.Write([]byte(`{"routes":[{"name":"openai","upstream":"https://api.openai.com/v1","header":"Authorization","stored_key":"OPENAI_API_KEY"}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"routes":[]}`))
		case r.Method == http.MethodPut && strings.Contains(r.URL.Path, "/secrets/"):
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			b.secretPuts = append(b.secretPuts, body)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/credential-brokers"):
			w.WriteHeader(b.routeStatus)
			if b.routeStatus == http.StatusOK {
				_, _ = io.Copy(w, r.Body)
				return
			}
			_, _ = w.Write([]byte(`{"error":"forbidden"}`))
		case r.Method == http.MethodDelete:
			b.deletes++
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func brokerSetArgs(url string, extra ...string) []string {
	return append([]string{"web", "OPENAI_API_KEY", "sk-test", "--broker", "openai", "--upstream", "https://api.openai.com/v1", "--api-url", url}, extra...)
}

func TestRun_AppsSecretsSetBroker_RouteFailure(t *testing.T) {
	for _, tc := range []struct {
		name               string
		existing, held     bool
		wantPuts, wantDels int
		wantCode           int
	}{
		{"new key is stored undeclared then removed", false, false, 1, 1, exitAPIError},
		{"existing key without a holding route is untouched", true, false, 0, 0, exitUsage},
		{"existing key behind its route is kept", true, true, 1, 0, exitAPIError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &brokerSecretServer{existing: tc.existing, heldRoute: tc.held, routeStatus: http.StatusForbidden}
			srv := fake.start(t)
			var o, e bytes.Buffer
			code := runAppsSecretsSet("levelrail-cli-test", brokerSetArgs(srv.URL), &o, &e, envMap(), strings.NewReader(""))
			if code != tc.wantCode || len(fake.secretPuts) != tc.wantPuts || fake.deletes != tc.wantDels {
				t.Fatalf("code=%d puts=%d deletes=%d stderr=%q", code, len(fake.secretPuts), fake.deletes, e.String())
			}
			for _, p := range fake.secretPuts {
				if p["declare_env"] != false {
					t.Errorf("secret stored declared: %v", p)
				}
			}
		})
	}
}

func TestRun_AppsSecretsSetBroker_EnvFileIsUsage(t *testing.T) {
	fake := &brokerSecretServer{routeStatus: http.StatusOK}
	srv := fake.start(t)
	var o, e bytes.Buffer
	args := []string{"web", "--env-file", "x.env", "--broker", "openai", "--upstream", "https://api.openai.com/v1", "--api-url", srv.URL}
	if code := runAppsSecretsSet("levelrail-cli-test", args, &o, &e, envMap(), strings.NewReader("")); code != exitUsage || len(fake.secretPuts) != 0 {
		t.Fatalf("code=%d puts=%d", code, len(fake.secretPuts))
	}
}

func TestRun_AppsSecretsSetBroker_ValueFromStdin(t *testing.T) {
	fake := &brokerSecretServer{routeStatus: http.StatusOK}
	srv := fake.start(t)
	args := []string{"web", "OPENAI_API_KEY", "-", "--broker", "openai", "--upstream", "https://api.openai.com/v1", "--api-url", srv.URL}
	var o, e bytes.Buffer
	if code := runAppsSecretsSet("levelrail-cli-test", args, &o, &e, envMap(), strings.NewReader("sk-from-stdin\n")); code != exitOK {
		t.Fatalf("code=%d stderr=%q", code, e.String())
	}
	if len(fake.secretPuts) != 1 || fake.secretPuts[0]["value"] != "sk-from-stdin" || fake.deletes != 0 {
		t.Fatalf("puts=%v deletes=%d", fake.secretPuts, fake.deletes)
	}
	if strings.Contains(o.String()+e.String(), "sk-from-stdin") {
		t.Error("value echoed")
	}
}
