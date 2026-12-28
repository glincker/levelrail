package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_AppsDeploysNote(t *testing.T) {
	for _, text := range []string{"broke checkout", ""} {
		var gotBody string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPut || r.URL.Path != "/api/v1/apps/web/deploys/att_1/note" {
				t.Errorf("request = %s %s", r.Method, r.URL.Path)
			}
			b, _ := io.ReadAll(r.Body)
			gotBody = string(b)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"id": "att_1", "note": text})
		}))
		stdout, _ := runCLIExpectOK(t, []string{"apps", "deploys", "note", "web", "att_1", text, "--api-url", srv.URL})
		srv.Close()
		if !strings.Contains(gotBody, `"note":"`+text+`"`) {
			t.Errorf("body = %q", gotBody)
		}
		want := "has no note"
		if text != "" {
			want = "note: " + text
		}
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout = %q, want %q", stdout, want)
		}
	}
}
