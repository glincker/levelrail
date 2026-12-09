package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestStatusIncidentCreateFromTemplate(t *testing.T) {
	var posted map[string]json.RawMessage
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, `[{"id":"t1","name":"outage","title":"API down","status":"identified","impact":"major","body":"Looking"}]`)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&posted)
		_, _ = io.WriteString(w, `{"id":"i1","kind":"incident","status":"identified"}`)
	}))
	defer srv.Close()

	var out, errOut bytes.Buffer
	code := runStatusPage("lr", []string{"incidents", "create", "--template", "outage", "--impact", "minor", "--api-url", srv.URL, "--token", "t"},
		&out, &errOut, func(string) (string, bool) { return "", false })
	if code != exitOK {
		t.Fatalf("exit = %d, stderr = %s", code, errOut.String())
	}
	for field, want := range map[string]string{"title": `"API down"`, "status": `"identified"`, "impact": `"minor"`, "body": `"Looking"`} {
		if got := string(posted[field]); got != want {
			t.Errorf("%s = %s, want %s", field, got, want)
		}
	}
}
