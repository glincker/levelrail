package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRun_FunctionsCopySettings(t *testing.T) {
	cases := []struct {
		name      string
		putStatus int
		args      []string
		code      int
		writes    int
		want      string
	}{
		{"plan only", 0, []string{"--dry-run"}, exitOK, 0, "timeout server default -> 45s"},
		{"copies each", 0, []string{"--yes"}, exitOK, 4, "updated"},
		{"refusal stops", http.StatusForbidden, []string{"--yes"}, exitAPIError, 1, "not_sent"},
		{"unclear is not resent", http.StatusBadGateway, []string{"--yes"}, exitAPIError, 1, "unconfirmed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			writes := []string{}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				parts := strings.Split(r.URL.Path, "/")
				name := parts[4]
				switch {
				case r.Method == http.MethodPut:
					var body map[string]any
					_ = json.NewDecoder(r.Body).Decode(&body)
					writes = append(writes, r.URL.Path)
					if tc.putStatus != 0 {
						w.WriteHeader(tc.putStatus)
						return
					}
					if parts[3] == "apps" {
						res, _ := body["resources"].(map[string]any)
						if len(body) != 1 || res["swap_memory_bytes"] != float64(2048) {
							t.Errorf("app body = %v", body)
						}
					}
					_ = json.NewEncoder(w).Encode(map[string]any{})
				case parts[3] == "apps":
					_ = json.NewEncoder(w).Encode(map[string]any{"name": name, "resources": map[string]any{"swap_memory_bytes": 2048}})
				case name == "src":
					_ = json.NewEncoder(w).Encode(map[string]any{"request_timeout_seconds": 45, "memory_bytes": 1024})
				default:
					_ = json.NewEncoder(w).Encode(map[string]any{})
				}
			}))
			t.Cleanup(srv.Close)
			var stdout, stderr bytes.Buffer
			args := append([]string{"functions", "copy-settings", "src", "--to", "one,two", "--token", "t", "--api-url", srv.URL}, tc.args...)
			code := run("levelrail-cli-test", args, &stdout, &stderr, envMap())
			if code != tc.code || len(writes) != tc.writes || !strings.Contains(stdout.String(), tc.want) {
				t.Fatalf("code=%d writes=%v out=%s err=%s", code, writes, stdout.String(), stderr.String())
			}
		})
	}
}

func TestServiceResourcesKeepEveryServerField(t *testing.T) {
	in := `{"memory_bytes":1,"request_memory_bytes":2,"request_nano_cpus":3,"gpu":{"count":-1,"device_ids":["0"]},"shm_size_bytes":4}`
	var res apiclient.ServiceResources
	if err := json.Unmarshal([]byte(in), &res); err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	var want, got map[string]any
	if err := errors.Join(json.Unmarshal([]byte(in), &want), json.Unmarshal(out, &got)); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("round trip = %s", out)
	}
}

func TestRun_FunctionsCopySettingsMemoryRefusals(t *testing.T) {
	cases := []struct {
		name      string
		swap      int
		protected bool
		args      []string
		code      int
		writes    int
		want      string
	}{
		{"swap below memory", 512, false, []string{"--yes"}, exitValidation, 0, "swap limit"},
		{"protected app", 0, true, []string{"--yes"}, exitValidation, 0, "is protected"},
		{"note with the plan", 0, false, []string{"--dry-run"}, exitOK, 0, "next restart"},
		{"unavailable is not resent", 0, false, []string{"--yes"}, exitAPIError, 1, "unconfirmed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			writes := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case r.Method == http.MethodPut:
					writes++
					w.WriteHeader(http.StatusServiceUnavailable)
				case strings.HasSuffix(r.URL.Path, "/protection"):
					_ = json.NewEncoder(w).Encode(map[string]any{"protected": tc.protected})
				case strings.HasPrefix(r.URL.Path, "/api/v1/apps/"):
					_ = json.NewEncoder(w).Encode(map[string]any{"resources": map[string]any{"swap_memory_bytes": tc.swap}})
				case strings.Contains(r.URL.Path, "/src/"):
					_ = json.NewEncoder(w).Encode(map[string]any{"memory_bytes": 1024})
				default:
					_ = json.NewEncoder(w).Encode(map[string]any{})
				}
			}))
			t.Cleanup(srv.Close)
			var stdout, stderr bytes.Buffer
			args := append([]string{"functions", "copy-settings", "src", "--to", "one", "--token", "t", "--api-url", srv.URL}, tc.args...)
			code := run("levelrail-cli-test", args, &stdout, &stderr, envMap())
			if code != tc.code || writes != tc.writes || !strings.Contains(stdout.String(), tc.want) {
				t.Fatalf("code=%d writes=%d out=%s err=%s", code, writes, stdout.String(), stderr.String())
			}
		})
	}
}
