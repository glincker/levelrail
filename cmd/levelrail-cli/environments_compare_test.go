package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEnvironmentsCompareExitCodeAndConfirmedCopy(t *testing.T) {
	var puts int
	var ifMatch, body string
	allowed := "true"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPut {
			b, _ := io.ReadAll(r.Body)
			puts, ifMatch, body = puts+1, r.Header.Get("If-Match"), string(b)
			_, _ = w.Write([]byte(`{}`))
			return
		}
		_, _ = w.Write([]byte(`{"a":{"id":"e1","name":"staging"},"b":{"id":"e2","name":"qa"},"look":1,"apps":[{"key":"web","app_a":"web-staging","app_b":"web-qa","status":"paired","items":[{"field":"health","group":"look","a":"readiness","b":""}],"health_copy":{"source_app":"web-staging","target_app":"web-qa","allowed":` + allowed + `,"reason":"protected","before":null,"after":{"readiness":{"path":"/up"}},"target_revision":"rev1","plan":"rev1-rev2"}}]}`))
	}))
	defer srv.Close()
	run := func(extra ...string) (int, string) {
		args := append([]string{"environments", "compare", "e1", "e2", "--project", "p", "--token", "t", "--api-url", srv.URL}, extra...)
		code, out, _ := runIaC(args, nil)
		return code, out
	}
	if code, out := run("--exit-code"); code != exitCheckFailed || !strings.Contains(out, "worth a look") {
		t.Fatalf("compare: code = %d, out = %q", code, out)
	}
	if code, out := run("--copy-health", "web-qa"); code != exitOK || !strings.Contains(out, "rev1-rev2") || puts != 0 {
		t.Fatalf("plan: code = %d, puts = %d, out = %q", code, puts, out)
	}
	if code, _ := run("--copy-health", "web-qa", "--confirm", "stale"); code == exitOK || puts != 0 {
		t.Fatalf("stale plan was applied")
	}
	if code, _ := run("--copy-health", "web-qa", "--confirm", "rev1-rev2"); code != exitOK || puts != 1 || ifMatch != `"rev1"` || !strings.Contains(body, "/up") {
		t.Fatalf("apply: puts = %d, if-match = %q, body = %q", puts, ifMatch, body)
	}
	allowed = "false"
	if code, _ := run("--copy-health", "web-qa", "--confirm", "rev1-rev2"); code == exitOK || puts != 1 {
		t.Fatal("a refused copy was applied")
	}
}
