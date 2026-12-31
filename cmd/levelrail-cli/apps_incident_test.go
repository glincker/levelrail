package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_AppsIncidentNextStep(t *testing.T) {
	entry := `{"at":"2026-01-01T00:00:00Z","source":"deploy","title":"failed"}`
	for name, body := range map[string]string{
		"with cause":    `{"entries":[` + entry + `],"probable_cause":` + entry + `}`,
		"without cause": `{"entries":[` + entry + `]}`,
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(body))
			}))
			defer srv.Close()
			out, _ := runCLIExpectOK(t, []string{"apps", "incident", "web", "--api-url", srv.URL})
			if got := strings.Contains(out, "apps diagnose web --fix"); got != (name == "with cause") {
				t.Errorf("next step shown = %v: %s", got, out)
			}
		})
	}
}
