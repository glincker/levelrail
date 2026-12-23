package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestUpdatesPending(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/update-center" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"classes":[{"class":"os","status":"unknown","unknown":1,"checked_at":"2026-01-02T03:04:05Z","items":[]}]}`))
	}))
	defer srv.Close()
	var out, errOut bytes.Buffer
	code := runUpdates("levelrail", []string{"pending", "--api-url", srv.URL, "--token", "t"}, &out, &errOut, func(string) (string, bool) { return "", false })
	if code != 0 || !strings.Contains(out.String(), "os: unknown") || !strings.Contains(out.String(), "checked_at=2026-01-02T03:04:05Z") {
		t.Fatalf("code = %d, out = %s, err = %s", code, out.String(), errOut.String())
	}
}

func TestUpdateApplyCommand(t *testing.T) {
	for _, tc := range []struct{ class, risk, want string }{
		{"images", "unknown", "apply: lr apps auto-update check web --apply"},
		{"templates", "low", "apply: lr apps template-upgrade bulk --app web (dry run, prints the confirm command)"},
		{"templates", "high", "preview: lr apps template-upgrade bulk --app web"},
		{"databases", "high", "preview: lr databases upgrades web"},
		{"platform", "medium", "preview: lr upgrade"},
	} {
		if got := updateApplyCommand("lr", tc.class, apiclient.UpdateCenterItem{ID: "web", Risk: tc.risk}); got != tc.want {
			t.Errorf("%s/%s = %q, want %q", tc.class, tc.risk, got, tc.want)
		}
	}
}
