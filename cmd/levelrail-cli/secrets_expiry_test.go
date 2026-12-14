package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestParseExpiresFlag(t *testing.T) {
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	for in, want := range map[string]string{
		"2027-01-02":           "2027-01-02",
		"90d":                  "2027-03-13T10:00:00Z",
		"2w":                   "2026-12-27T10:00:00Z",
		"48h":                  "2026-12-15T10:00:00Z",
		"2027-01-02T03:04:05Z": "2027-01-02T03:04:05Z",
	} {
		if got, err := parseExpiresFlag(in, now); err != nil || got != want {
			t.Errorf("parseExpiresFlag(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := parseExpiresFlag("soon", now); err == nil {
		t.Error("want an error for an unparseable value")
	}
}

func TestRun_SecretsExpiring(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Path + "?" + r.URL.RawQuery
		_ = json.NewEncoder(w).Encode(map[string]any{"warn_days": 14, "items": []map[string]any{
			{"app": "web", "key": "API_KEY", "expires_at": "2026-12-20T00:00:00Z", "days_left": 6},
		}})
	}))
	defer srv.Close()
	stdout, _ := runCLIExpectOK(t, []string{"secrets", "expiring", "--days", "30", "--api-url", srv.URL})
	if gotQuery != "/api/v1/secrets/expiring?days=30" || !strings.Contains(stdout, "web") || !strings.Contains(stdout, "API_KEY") {
		t.Errorf("query = %q stdout = %q", gotQuery, stdout)
	}
}

func TestRun_AppsSecretsExpirySetsDate(t *testing.T) {
	var gotMethod, gotPath string
	var body map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	runCLIExpectOK(t, []string{"apps", "secrets", "expiry", "web", "API_KEY", "--expires", "2099-01-01", "--api-url", srv.URL})
	if gotMethod != http.MethodPut || gotPath != "/api/v1/apps/web/secrets/API_KEY/expiry" || body["expires_at"] != "2099-01-01" {
		t.Errorf("request = %s %s %v", gotMethod, gotPath, body)
	}
}
