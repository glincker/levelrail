package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMonitorsCreateFrom_CopiesDefinitionNotSecrets(t *testing.T) {
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`[{"id":"mon_1","name":"Site","kind":"http","url":"https://example.com","contains":"ok","header_names":["Authorization"],"enabled":false,"state":"down"}]`))
			return
		}
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		_, _ = w.Write([]byte(`{"id":"mon_2","name":"Copy","kind":"http"}`))
	}))
	t.Cleanup(srv.Close)

	_, stderr := runCLIExpectOK(t, []string{"monitors", "create", "--from", "mon_1", "--name", "Copy", "--api-url", srv.URL})
	for _, want := range []string{`"name":"Copy"`, `"url":"https://example.com"`, `"contains":"ok"`} {
		if !strings.Contains(body, want) {
			t.Errorf("body = %s, missing %s", body, want)
		}
	}
	for _, not := range []string{"mon_1", "header_names", "Authorization", `"enabled"`, `"state"`} {
		if strings.Contains(body, not) {
			t.Errorf("body = %s, must not contain %s", body, not)
		}
	}
	if !strings.Contains(stderr, "Authorization") {
		t.Errorf("stderr = %q, want the header that was not copied", stderr)
	}
}

func TestMonitorsPauseAll_SkipsPausedAndNamesFailures(t *testing.T) {
	var patched []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`[{"id":"mon_1","name":"A","enabled":true},{"id":"mon_2","name":"B","enabled":false},{"id":"mon_3","name":"C","enabled":true}]`))
			return
		}
		patched = append(patched, r.URL.Path)
		if strings.HasSuffix(r.URL.Path, "mon_3") {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"boom"}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"mon_1"}`))
	}))
	t.Cleanup(srv.Close)

	stderr := runCLIExpectAPIError(t, []string{"monitors", "pause", "--all", "--api-url", srv.URL})
	if len(patched) != 2 {
		t.Errorf("patched = %v, want the two enabled monitors", patched)
	}
	if !strings.Contains(stderr, "C (mon_3)") {
		t.Errorf("stderr = %q, want the failed monitor named", stderr)
	}
}
