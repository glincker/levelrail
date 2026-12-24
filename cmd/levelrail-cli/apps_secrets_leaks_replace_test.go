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

// leakServer is a control plane with one app and one finding of each kind.
type leakServer struct {
	outcome     string
	printAgain  bool
	restartCode int
	rotateFail  string
	app         string
	changeAfter int
	secretReads int
	restarted   bool
	calls       []string
	value       string
}

func (s *leakServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	started := time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)
	path := strings.TrimPrefix(r.URL.Path, "/api/v1")
	if r.Method != http.MethodGet {
		s.calls = append(s.calls, r.Method+" "+path)
	}
	write := func(body string) { _, _ = io.WriteString(w, body) } //nolint:gosec // G705: fixed JSON from this test server, no request data
	switch r.Method + " " + path {
	case "GET /apps/web/secret-leaks":
		seen := "2026-01-02T00:00:00Z"
		finding := func(id, kind, name string) string {
			return `{"id":"` + id + `","app":"web","kind":"` + kind + `","name":"` + name + `","count":3,"last_seen":"` + seen + `"}`
		}
		write("[" + strings.Join([]string{finding("sl_own", "secret", "API_KEY"), finding("sl_shared", "secret", "SHARED_KEY"),
			finding("sl_vault", "secret", "VAULT_KEY"), finding("sl_db", "secret", "DATABASE_URL"), finding("sl_shape", "shape", "aws-access-key")}, ",") + "]")
	case "GET /apps/web":
		write(s.app)
	case "GET /apps/web/secrets":
		s.secretReads++
		updated := "2025-01-01T00:00:00Z"
		if s.changeAfter > 0 && s.secretReads > s.changeAfter {
			updated = "2026-01-02T12:00:00Z"
		}
		// VAULT_KEY and DATABASE_URL are also stored on the app, but the other source wins at start.
		write(`[{"key":"API_KEY","updated_at":"` + updated + `"},{"key":"VAULT_KEY"},{"key":"DATABASE_URL"}]`)
	case "GET /apps/web/env/bound":
		write(`[{"key":"DATABASE_URL","source":"database","source_name":"main","field":"url","masked":true}]`)
	case "GET /projects/p1/env/secrets":
		write(`["SHARED_KEY"]`)
	case "GET /apps/web/deploy-attempts":
		list := `{"id":"d_old","source":"restart","status":"succeeded","outcome":"healthy"}`
		if s.restarted {
			list = `{"id":"d_new","source":"restart","started_at":"` + started.Format(time.RFC3339) + `"},` + list
		}
		write("[" + list + "]")
	case "GET /apps/web/deploys/d_new":
		write(`{"id":"d_new","outcome":"` + s.outcome + `"}`)
	case "POST /apps/web/secrets/API_KEY/rotate":
		var body struct {
			Value string `json:"value"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		s.value = body.Value
		switch s.rotateFail {
		case "lost":
			panic(http.ErrAbortHandler)
		case "same":
			w.WriteHeader(http.StatusConflict)
			write(`{"error":"same value","code":"secret_same_value"}`)
			return
		}
		write(`{"key":"API_KEY","previous_expires_at":"2026-01-04T00:00:00Z"}`)
	case "POST /apps/web/restart":
		if s.restartCode != 0 {
			w.WriteHeader(s.restartCode)
			write(`{"error":"node is offline"}`)
			return
		}
		s.restarted = true
		write(`{"name":"web"}`)
	case "POST /apps/web/secret-leaks/sl_own/dismiss":
		var body struct {
			Since time.Time `json:"resolved_since"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if !body.Since.Equal(started) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if s.printAgain {
			w.WriteHeader(http.StatusConflict)
			write(`{"error":"seen again","code":"secret_seen_again"}`)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusNotFound)
		write(`{"error":"not found"}`)
	}
}

const (
	leakTestApp   = `{"name":"web","project_id":"p1","secret_env":["API_KEY","VAULT_KEY","DATABASE_URL"],"vault_env":{"VAULT_KEY":{}}}`
	leakTestValue = "the-new-value-1234"
	leakFinish    = "lr apps restart web --wait && lr apps secrets leaks web --dismiss sl_own"
	leakRotate    = "POST /apps/web/secrets/API_KEY/rotate"
	leakRestart   = "POST /apps/web/restart"
	leakDismiss   = "POST /apps/web/secret-leaks/sl_own/dismiss"
)

func runLeakCLI(t *testing.T, s *leakServer, args ...string) (int, string) {
	t.Helper()
	if s.app == "" {
		s.app = leakTestApp
	}
	srv := httptest.NewServer(s)
	defer srv.Close()
	var out, errOut bytes.Buffer
	code := run("lr", append([]string{"apps", "secrets", "leaks", "web", "--api-url", srv.URL}, args...), &out, &errOut, envMap())
	all := out.String() + errOut.String()
	if strings.Contains(all, leakTestValue) {
		t.Fatalf("the new value was printed: %s", all)
	}
	return code, all
}

func TestLeakReplace(t *testing.T) {
	file := filepath.Join(t.TempDir(), "v")
	if err := os.WriteFile(file, []byte(leakTestValue+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	own := []string{"--replace", "sl_own", "--value-file", file, "--yes"}
	cases := []struct {
		name  string
		srv   leakServer
		args  []string
		code  int
		calls []string
		want  string
	}{
		{"healthy restart closes it", leakServer{outcome: "healthy"}, own, exitOK, []string{leakRotate, leakRestart, leakDismiss}, "finding sl_own closed"},
		{"failed restart leaves it open", leakServer{outcome: "failed"}, own, exitDeployNotHealthy, []string{leakRotate, leakRestart}, "stays open"},
		{"refused restart never reads an old deploy", leakServer{restartCode: http.StatusConflict}, own, exitAPIError, []string{leakRotate, leakRestart}, "was not confirmed"},
		{"timeout leaves it open", leakServer{outcome: "in_progress"}, append(own, "--timeout", "20ms"), exitDeployTimeout, []string{leakRotate, leakRestart}, "stays open"},
		{"printed again leaves it open", leakServer{outcome: "healthy", printAgain: true}, own, exitCheckFailed, []string{leakRotate, leakRestart, leakDismiss}, "printed API_KEY again"},
		{"lost response names the way to finish", leakServer{rotateFail: "lost"}, own, exitNetwork, []string{leakRotate}, leakFinish},
		{"same value names the way to finish", leakServer{rotateFail: "same"}, own, exitAPIError, []string{leakRotate}, leakFinish},
		{"changed since the plan", leakServer{changeAfter: 1}, own, exitValidation, nil, "changed after the plan"},
		{"dry run", leakServer{}, []string{"--replace", "sl_own", "--dry-run"}, exitOK, nil, "stored 2025-01-01T00:00:00Z"},
		{"not confirmed", leakServer{}, own[:4], exitValidation, nil, "--yes"},
		{"no value source", leakServer{}, []string{"--replace", "sl_own", "--yes"}, exitValidation, nil, "--value-file"},
		{"value typed as the path is not echoed", leakServer{}, []string{"--replace", "sl_own", "--value-file", leakTestValue, "--yes"}, exitValidation, nil, "could not read"},
		{"shared secret", leakServer{}, []string{"--replace", "sl_shared", "--generate", "--yes"}, exitValidation, nil, "shared-env rotate --scope project --id p1 SHARED_KEY --value-file PATH"},
		{"vault wins over the stored secret", leakServer{}, []string{"--replace", "sl_vault", "--generate", "--yes"}, exitValidation, nil, "external secret store"},
		{"database credential", leakServer{}, []string{"--replace", "sl_db", "--generate", "--yes"}, exitValidation, nil, "databases rotate-password main"},
		{"key shape", leakServer{}, []string{"--replace", "sl_shape", "--generate", "--yes"}, exitValidation, nil, "revoke it at its issuer"},
		{"stopped app", leakServer{app: strings.Replace(leakTestApp, "{", `{"suspended":true,`, 1)}, own, exitValidation, nil, "is stopped"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, out := runLeakCLI(t, &tc.srv, tc.args...)
			if code != tc.code || !strings.Contains(out, tc.want) {
				t.Fatalf("exit = %d, want %d with %q:\n%s", code, tc.code, tc.want, out)
			}
			if got := strings.Join(tc.srv.calls, ","); got != strings.Join(tc.calls, ",") {
				t.Fatalf("writes = %s, want %v", got, tc.calls)
			}
			if len(tc.calls) > 0 && tc.srv.value != leakTestValue {
				t.Fatal("the value from the file was not stored")
			}
		})
	}
}

func TestLeakListShowsNextStep(t *testing.T) {
	_, out := runLeakCLI(t, &leakServer{})
	for _, want := range []string{"NEXT", "--replace sl_own", "shared-env rotate --scope project --id p1 SHARED_KEY --value-file PATH", "databases rotate-password main", "revoke the key at its issuer"} {
		if !strings.Contains(out, want) {
			t.Errorf("list lacks %q:\n%s", want, out)
		}
	}
}

func TestSharedEnvRotateValueFile(t *testing.T) {
	dir := t.TempDir()
	file, empty := filepath.Join(dir, "v"), filepath.Join(dir, "empty")
	for path, content := range map[string]string{file: leakTestValue + "\n", empty: "\n"} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name string
		args []string
		code int
		sent []string
	}{
		{"value from the file", []string{"--value-file", file}, exitOK, []string{leakTestValue}},
		{"empty file", []string{"--value-file", empty}, exitValidation, nil},
		{"empty path never generates", []string{"--value-file", ""}, exitValidation, nil},
		{"value typed as the path is not echoed", []string{"--value-file", leakTestValue}, exitValidation, nil},
		{"both", []string{"--value-file", file, "--value", "x"}, exitValidation, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var sent []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					Value string `json:"value"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				sent = append(sent, body.Value)
				w.WriteHeader(http.StatusNoContent)
			}))
			defer srv.Close()
			var out, errOut bytes.Buffer
			args := append([]string{"shared-env", "rotate", "--scope", "project", "--id", "p1", "SHARED_KEY", "--api-url", srv.URL}, tc.args...)
			if code := run("lr", args, &out, &errOut, envMap()); code != tc.code {
				t.Fatalf("exit = %d, want %d: %s", code, tc.code, errOut.String())
			}
			if strings.Join(sent, ",") != strings.Join(tc.sent, ",") {
				t.Fatalf("requests sent = %d, want %d with the file's value", len(sent), len(tc.sent))
			}
			if strings.Contains(out.String()+errOut.String(), leakTestValue) {
				t.Fatal("the value was printed")
			}
		})
	}
}
