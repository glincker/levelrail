package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_ArchiveBrowse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"table":"audit_log","total":7,"rows":[{"id":"a1","n":1000000}]}`))
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"archive", "browse", "arc_1", "--table", "audit_log", "--api-url", srv.URL})
	for _, want := range []string{"ID", "a1", "1000000", "1 of 7 rows"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout missing %q: %s", want, stdout)
		}
	}
	jsonOut, _ := runCLIExpectOK(t, []string{"archive", "browse", "arc_1", "--table", "audit_log", "--json", "--api-url", srv.URL})
	if !strings.Contains(jsonOut, `"total"`) {
		t.Errorf("json output = %q", jsonOut)
	}

	var out, errOut strings.Builder
	code := run("levelrail-cli-test", []string{"archive", "browse", "arc_1", "--api-url", srv.URL}, &out, &errOut, func(string) (string, bool) { return "", false })
	if code == exitOK || !strings.Contains(errOut.String()+out.String(), "--table is required") {
		t.Fatalf("code = %d, stderr = %q", code, errOut.String())
	}
}
