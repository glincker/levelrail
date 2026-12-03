package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRoleExpiresIn(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for in, want := range map[string]string{"": "", "8h": "8h0m0s", "2026-01-01T02:00:00Z": "2h0m0s"} {
		if got, err := roleExpiresIn(in, now); err != nil || got != want {
			t.Errorf("roleExpiresIn(%q) = %q %v, want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"soon", "-1h", "2025-12-31T00:00:00Z"} {
		if _, err := roleExpiresIn(in, now); err == nil {
			t.Errorf("roleExpiresIn(%q) accepted", in)
		}
	}
}

func TestRun_UsersRoleSetExpires(t *testing.T) {
	prev := promptHidden
	promptHidden = func(io.Writer, string) (string, error) { return "pw", nil }
	t.Cleanup(func() { promptHidden = prev })
	for name, confirmed := range map[string]bool{"confirmed": true, "server ignored it": false} {
		t.Run(name, func(t *testing.T) {
			var body string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method == http.MethodGet {
					_ = json.NewEncoder(w).Encode([]roleResource{{ID: "role_qa", Name: "qa"}})
					return
				}
				b, _ := io.ReadAll(r.Body)
				body = string(b)
				out := userResource{ID: "user_1", Email: "g@example.com"}
				if confirmed {
					end := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
					out.RoleExpiresAt = &end
				}
				_ = json.NewEncoder(w).Encode(out)
			}))
			t.Cleanup(srv.Close)
			args := []string{"users", "role", "set", "user_1", "qa", "--expires", "8h", "--api-url", srv.URL, "--token", "t"}
			var stdout, stderr strings.Builder
			code := run("levelrail-cli-test", args, &stdout, &stderr, envMap())
			if (code == exitOK) != confirmed {
				t.Fatalf("exit = %d, stdout=%q stderr=%q", code, stdout.String(), stderr.String())
			}
			if !strings.Contains(body, `"expires_in":"8h0m0s"`) || !strings.Contains(body, `"password":"pw"`) {
				t.Fatalf("body = %s", body)
			}
		})
	}
}
