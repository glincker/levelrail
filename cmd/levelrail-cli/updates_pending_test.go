package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
