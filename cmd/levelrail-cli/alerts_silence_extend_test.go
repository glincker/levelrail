package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAlertsSilencesExtend(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`[{"id":"s1","source":"manual","can_change":true,"reason":"work","matchers":{"apps":["web"]},"ends_at":"2030-01-01T00:00:00Z"},{"id":"m1","source":"window","can_change":true}]`))
			return
		}
		b, _ := io.ReadAll(r.Body)
		calls = append(calls, r.Method+" "+r.URL.Path+" "+string(b))
		_, _ = w.Write([]byte(`{"id":"s2"}`))
	}))
	t.Cleanup(srv.Close)
	runCLIExpectOK(t, []string{"alerts", "silences", "extend", "s1", "--for", "1h", "--api-url", srv.URL})
	if len(calls) != 2 || !strings.HasPrefix(calls[0], "POST /api/v1/alert-silences ") || !strings.HasPrefix(calls[1], "DELETE /api/v1/alert-silences/s1") {
		t.Fatalf("calls = %v", calls)
	}
	for _, want := range []string{`"apps":["web"]`, `"reason":"work"`, `"ends_at":"2030-01-01T01:00:00Z"`} {
		if !strings.Contains(calls[0], want) {
			t.Errorf("create body %s lacks %s", calls[0], want)
		}
	}
	calls = nil
	var out, errb strings.Builder
	if code := run("levelrail-cli-test", []string{"alerts", "silences", "extend", "m1", "--for", "1h", "--api-url", srv.URL}, &out, &errb, envMap()); code != exitValidation || len(calls) != 0 {
		t.Errorf("maintenance silence: code %d, calls %v", code, calls)
	}
}
