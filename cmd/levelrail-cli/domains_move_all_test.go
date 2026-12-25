package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDomainsMoveAllSendsTheShownPlanAndReportsItsOwnMove(t *testing.T) {
	var started string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST /api/v1/domains/moves/plan":
			_, _ = io.WriteString(w, `{"from":"old.com","to":"new.io","plan_hash":"h1","hosts":[{"app":"web","old_host":"app.old.com","new_host":"app.new.io","dns":"ready","blockers":[]}],"apps":[]}`)
		case "POST /api/v1/domains/moves":
			raw, _ := io.ReadAll(r.Body)
			started = string(raw)
			w.WriteHeader(http.StatusAccepted)
			_, _ = io.WriteString(w, `{"id":"m1","from":"old.com","to":"new.io","status":"running"}`)
		case "GET /api/v1/domains/moves/m1/progress":
			_, _ = io.WriteString(w, `{"id":"m1","from":"old.com","to":"new.io","status":"needs_attention","hosts":[{"app":"web","old_host":"app.old.com","new_host":"app.new.io","state":"waiting","reason":"not_serving"}]}`)
		case "GET /api/v1/domains/moves/m2/progress":
			_, _ = io.WriteString(w, `{"id":"m2","from":"old.com","to":"new.io","status":"interrupted","undoing":true}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	call := func(args ...string) (int, string) {
		var out, errOut bytes.Buffer
		code := run("levelrail-cli-test", append(append([]string{"domains", "move-all"}, args...), "--api-url", srv.URL), &out, &errOut, envMap())
		return code, out.String()
	}

	if code, _ := call("old.com", "new.io", "--dry-run"); code != exitOK || started != "" {
		t.Fatalf("dry run exit %d, sent %q", code, started)
	}
	if code, _ := call("old.com", "new.io"); code == exitOK || started != "" {
		t.Fatalf("without --yes: exit %d, sent %q", code, started)
	}
	code, out := call("old.com", "new.io", "--yes", "--poll", "1ms")
	if code != exitCheckFailed || !strings.Contains(started, `"plan_hash":"h1"`) || !strings.Contains(out, "not_serving") {
		t.Errorf("exit %d sent %q out %q", code, started, out)
	}
	if strings.Contains(out, "Continue undo") {
		t.Errorf("a move that goes forward offers to continue an undo: %q", out)
	}
	if _, out := call("status", "m2"); !strings.Contains(out, "Continue undo: domains move-all resume m2") {
		t.Errorf("status of an unfinished undo = %q", out)
	}
}
