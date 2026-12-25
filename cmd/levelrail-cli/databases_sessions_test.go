package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDatabasesUnblockShowsBlockerAndNeedsItToEnd(t *testing.T) {
	var posts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			posts = append(posts, r.URL.Path)
			_, _ = w.Write([]byte(`{"action":"end","done":true,"session":{"pid":42,"user":"app"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"may_act":true,"diagnosis":{"status":"blocked","summary":"Session 42 blocks 1 other session(s).","next_step":"End the session.","root":{"pid":42,"started":"t1","can_act":true,"blocked_by":[]}},"timeouts":[]}`))
	}))
	defer srv.Close()
	run := func(args ...string) (int, string) {
		var out, errOut bytes.Buffer
		code := runDatabasesUnblock("levelrail", append(args, "--api-url", srv.URL, "--token", "x", "main"), &out, &errOut, func(string) (string, bool) { return "", false })
		return code, out.String() + errOut.String()
	}
	if code, out := run(); code != exitOK || !strings.Contains(out, "--session 42 --started \"t1\"") || len(posts) != 0 {
		t.Fatalf("code = %d posts = %v out = %s", code, posts, out)
	}
	if code, _ := run("--yes"); code == exitOK || len(posts) != 0 {
		t.Fatalf("--yes without the shown session must be refused, posts = %v", posts)
	}
	if code, out := run("--yes", "--session", "42", "--started", "t1"); code != exitOK || len(posts) != 1 || !strings.HasSuffix(posts[0], "/sessions/42/end") {
		t.Fatalf("code = %d posts = %v out = %s", code, posts, out)
	}
}

func TestDatabasesSessionsCancelNeedsTheShownStatement(t *testing.T) {
	var posted string
	truncated := "false"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			body, _ := io.ReadAll(r.Body)
			posted = string(body)
			_, _ = w.Write([]byte(`{"action":"cancel","done":true,"session":{"pid":42,"user":"app"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"truncated":` + truncated + `,"access":{"blocking_visible":false,"blind_spots":[{"locks":"row","cause":"no_grant","detail":"denied"}]},"sessions":[{"pid":42,"started":"t1","statement_id":"s1","blocked_by":[]}]}`))
	}))
	defer srv.Close()
	run := func(args ...string) (int, string) {
		var out, errOut bytes.Buffer
		code := runDatabasesSessions("levelrail", append(args, "--api-url", srv.URL, "--token", "x"), &out, &errOut, func(string) (string, bool) { return "", false })
		return code, out.String() + errOut.String()
	}
	if code, out := run("main", "--blocked"); code != exitOK || !strings.Contains(out, "blocking: unknown") || !strings.Contains(out, "row lock waits not read: no_grant (denied)") {
		t.Fatalf("code = %d out = %s", code, out)
	}
	if code, out := run("cancel", "main", "42"); code != exitOK || !strings.Contains(out, `--started "t1" --statement "s1"`) {
		t.Fatalf("code = %d out = %s", code, out)
	}
	if code, _ := run("cancel", "main", "42", "--yes", "--started", "t1"); code == exitOK || posted != "" {
		t.Fatalf("a cancel without the statement must be refused, posted = %s", posted)
	}
	if code, out := run("cancel", "main", "42", "--yes", "--started", "t1", "--statement", "s1"); code != exitOK || !strings.Contains(posted, `"statement_id":"s1"`) {
		t.Fatalf("code = %d posted = %s out = %s", code, posted, out)
	}
	if _, out := run("end", "main", "43"); !strings.Contains(out, "already gone") {
		t.Fatalf("out = %s", out)
	}
	truncated = "true"
	if _, out := run("end", "main", "43"); strings.Contains(out, "already gone") || !strings.Contains(out, "not among") {
		t.Fatalf("a session beyond the limit was reported as gone: %s", out)
	}
}

func TestDatabasesSessionTimeoutsLeaveOptionalOnesOut(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"diagnosis":{"status":"blocked"},"timeouts":[{"name":"idle_in_transaction_session_timeout","current":"","suggested":"300000"},{"name":"statement_timeout","current":"","suggested":"60000","optional":true,"note":"Cancels migrations."}]}`))
	}))
	defer srv.Close()
	var out, errOut bytes.Buffer
	code := runDatabasesSessions("levelrail", []string{"timeouts", "main", "--api-url", srv.URL, "--token", "x"}, &out, &errOut, func(string) (string, bool) { return "", false })
	_, command, _ := strings.Cut(out.String(), "nothing was changed")
	if code != exitOK || !strings.Contains(out.String(), "optional. Cancels migrations.") || !strings.Contains(command, "idle_in_transaction_session_timeout=300000") || strings.Contains(command, "statement_timeout=60000") {
		t.Fatalf("code = %d out = %s %s", code, out.String(), errOut.String())
	}
}
