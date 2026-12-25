package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAppsUnsaved(t *testing.T) {
	t.Parallel()
	posted, stuck := "", false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost:
			b, _ := io.ReadAll(r.Body)
			posted = string(b)
			_, _ = w.Write([]byte(`{"run":{"id":"r1","state":"done","step":"wait","message":"Kept"}}`))
		case strings.HasSuffix(r.URL.Path, "/plan"):
			_, _ = w.Write([]byte(`{"plan_hash":"h1","plan":{"app":"web","folders":[{"path":"/app/data","volume":"data","files":1,"bytes":5}],"lost":[{"path":"/app/db"}],"declare":[{"file":"app.yaml","text":"volumes:\n  - name: data\n"}]}}`))
		case r.URL.Path == "/api/v1/storage/unsaved-data":
			_, _ = w.Write([]byte(`{"items":[{"app":"web","status":"not_checked","code":"other_server"}],"found":0,"not_checked":1}`))
		case stuck:
			_, _ = w.Write([]byte(`{"app":"web","status":"not_checked","give_up_hash":"g1","run":{"id":"r0","state":"stopped","message":"the old container is gone"}}`))
		default:
			_, _ = w.Write([]byte(`{"app":"web","status":"found","summary":"web keeps files","can_keep":true}`))
		}
	}))
	defer srv.Close()
	run := func(want int, args ...string) string {
		t.Helper()
		var out, errOut bytes.Buffer
		if code := runAppsUnsaved("cli", append(args, "--api-url", srv.URL, "--token", "t"), &out, &errOut, func(string) (string, bool) { return "", false }); code != want {
			t.Fatalf("%v: exit %d, want %d: %s", args, code, want, errOut.String())
		}
		return out.String()
	}
	run(exitOK, "web")
	run(exitCheckFailed, "web", "--exit-code")
	if out := run(exitCheckFailed, "--exit-code"); !strings.Contains(out, "not checked") {
		t.Errorf("an unchecked app must not read as clean: %s", out)
	}
	for _, args := range [][]string{{"keep", "web"}, {"keep", "web", "--yes", "--dry-run"}} {
		if out := run(exitOK, args...); posted != "" || !strings.Contains(out, "LOST   /app/db") || !strings.Contains(out, "  - name: data") {
			t.Fatalf("%v wrote or showed too little: %q %s", args, posted, out)
		}
	}
	if run(exitOK, "keep", "web", "--yes"); !strings.Contains(posted, `"plan_hash":"h1"`) || !strings.Contains(posted, `"volume":"data"`) {
		t.Errorf("posted %s", posted)
	}
	posted = ""
	run(exitValidation, "keep", "web", "--start-without-files", "--yes")
	stuck = true
	if out := run(exitOK, "keep", "web", "--start-without-files"); posted != "" || !strings.Contains(out, "old container is gone") {
		t.Errorf("giving up must first say what is lost: %q %s", posted, out)
	}
	if run(exitOK, "keep", "web", "--start-without-files", "--yes"); !strings.Contains(posted, `"plan_hash":"g1"`) || !strings.Contains(posted, `"give_up":true`) {
		t.Errorf("posted %s", posted)
	}
}
