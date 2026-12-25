package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_AppsEnvNoteAndList(t *testing.T) {
	var put string
	notesStatus := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			put = r.URL.Path + " " + string(body)
			_, _ = w.Write([]byte(`{"key":"API_KEY","note":"from billing"}`))
		case strings.HasSuffix(r.URL.Path, "/env/notes"):
			w.WriteHeader(notesStatus)
			_, _ = w.Write([]byte(`{"notes":{"API_KEY":"from billing"}}`))
		default:
			_, _ = w.Write([]byte(`{"name":"web","env":{"PORT":"3000"},"secret_env":["API_KEY"]}`))
		}
	}))
	defer srv.Close()

	runCLIExpectOK(t, []string{"apps", "env", "note", "web", "API_KEY", "from billing", "--api-url", srv.URL})
	if !strings.HasPrefix(put, "/api/v1/apps/web/env/notes/API_KEY ") || !strings.Contains(put, "from billing") {
		t.Errorf("request = %s", put)
	}

	list := []string{"apps", "env", "list", "web", "--api-url", srv.URL}
	if stdout, _ := runCLIExpectOK(t, list); stdout != "API_KEY\tsecret\tfrom billing\nPORT\tplain\n" {
		t.Errorf("list = %q", stdout)
	}
	notesStatus = http.StatusNotFound
	if stdout, _ := runCLIExpectOK(t, list); stdout != "API_KEY\tsecret\nPORT\tplain\n" {
		t.Errorf("list on an older server = %q", stdout)
	}
}
