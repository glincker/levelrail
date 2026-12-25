package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type usersOffboardFake struct {
	plan   string
	result string
	posts  []string
}

func (f *usersOffboardFake) serve(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/users":
			_, _ = io.WriteString(w, `[{"id":"user_1","email":"pat@example.com"}]`)
		case "GET /api/v1/users/user_1/offboarding":
			_, _ = io.WriteString(w, f.plan)
		case "POST /api/v1/users/user_1/offboarding":
			raw, _ := io.ReadAll(r.Body)
			f.posts = append(f.posts, string(raw))
			_, _ = io.WriteString(w, f.result)
		case "POST /api/v1/users/user_1/enable":
			f.posts = append(f.posts, "enable")
			_, _ = io.WriteString(w, `{"id":"user_1","email":"pat@example.com"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func usersOffboardRun(args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := run("levelrail-cli-test", append([]string{"users", "offboard"}, args...), &stdout, &stderr, envMap())
	return code, stdout.String(), stderr.String()
}

const usersOffboardPlanJSON = `{"user":{"id":"user_1","email":"pat@example.com"},
	"tokens":[{"id":"tok_1","name":"ci\u001b[31m","kind":"user"}],
	"stops":[{"kind":"pipeline","id":"pl_1","name":"release","target":"web"}],
	"mailboxes":[{"address":"pat@example.test"}],"not_tracked":["scheduled_tasks","node_join_tokens"],"blockers":[],"can_remove":true,"can_disable":true,"plan_hash":"h1"}`

func TestUsersOffboard_PlanThenRun(t *testing.T) {
	f := &usersOffboardFake{plan: usersOffboardPlanJSON, result: `{"user_id":"user_1","email":"pat@example.com","outcome":"removed","steps":[{"step":"tokens","status":"done","count":1}]}`}
	url := f.serve(t)

	code, stdout, _ := usersOffboardRun("pat@example.com", "--dry-run", "--api-url", url)
	if code != exitOK || len(f.posts) != 0 {
		t.Fatalf("dry run: exit %d, posts %v", code, f.posts)
	}
	if !strings.Contains(stdout, "pat@example.test") || !strings.Contains(stdout, "server join commands") {
		t.Fatalf("plan hides mailboxes or join commands: %q", stdout)
	}
	if !strings.Contains(stdout, "release") || !strings.Contains(stdout, "never") || strings.Contains(stdout, "\x1b") {
		t.Fatalf("plan = %q", stdout)
	}
	if code, _, stderr := usersOffboardRun("user_1", "--api-url", url); code != exitValidation || len(f.posts) != 0 {
		t.Fatalf("no confirmation: exit %d, posts %v, stderr %q", code, f.posts, stderr)
	}

	code, stdout, _ = usersOffboardRun("user_1", "--yes", "--json", "--api-url", url)
	var doc usersOffboardDoc
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil || code != exitOK {
		t.Fatalf("exit %d, not one JSON document: %v (%q)", code, err, stdout)
	}
	if doc.Result == nil || doc.Result.Outcome != "removed" || len(f.posts) != 1 || !strings.Contains(f.posts[0], `"plan_hash":"h1"`) || !strings.Contains(f.posts[0], `"keep_user":false`) {
		t.Fatalf("doc %+v, posts %v", doc, f.posts)
	}
}

func TestUsersOffboard_BlockedAndPartial(t *testing.T) {
	blocked := strings.NewReplacer(`"blockers":[]`, `"blockers":[{"code":"scim_managed","fix_path":"/x","removal_only":true}]`, `"can_remove":true`, `"can_remove":false`).Replace(usersOffboardPlanJSON)
	f := &usersOffboardFake{plan: blocked, result: `{"user_id":"user_1","email":"pat@example.com","outcome":"incomplete","steps":[{"step":"tokens","status":"failed","count":0,"error":"broken"},{"step":"sessions","status":"not_run","count":0}]}`}
	url := f.serve(t)

	code, stdout, _ := usersOffboardRun("user_1", "--yes", "--api-url", url)
	if code != exitAPIError || len(f.posts) != 0 || !strings.Contains(stdout, "SCIM") {
		t.Fatalf("blocked: exit %d, posts %v, stdout %q", code, f.posts, stdout)
	}
	code, stdout, _ = usersOffboardRun("user_1", "--yes", "--keep-user", "--api-url", url)
	if code != exitAPIError || len(f.posts) != 1 || !strings.Contains(f.posts[0], `"keep_user":true`) || !strings.Contains(stdout, "not run") {
		t.Fatalf("partial: exit %d, posts %v, stdout %q", code, f.posts, stdout)
	}
}

func TestUsersOffboard_KeepSaysHowToUndoAndPendingMailFails(t *testing.T) {
	f := &usersOffboardFake{plan: usersOffboardPlanJSON, result: `{"user_id":"user_1","email":"pat@example.com","outcome":"disabled","steps":[{"step":"mailboxes","status":"pending","count":0}],"pending_mailboxes":["pat@example.test"]}`}
	url := f.serve(t)
	if _, stdout, _ := usersOffboardRun("user_1", "--dry-run", "--keep-user", "--api-url", url); !strings.Contains(stdout, "users enable user_1") {
		t.Fatalf("plan = %q", stdout)
	}
	code, stdout, stderr := usersOffboardRun("user_1", "--yes", "--keep-user", "--api-url", url)
	if code != exitAPIError || !strings.Contains(stdout, "not finished yet") || !strings.Contains(stderr, "pat@example.test") {
		t.Fatalf("pending mailbox: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestUsersEnable(t *testing.T) {
	f := &usersOffboardFake{}
	stdout, _ := runCLIExpectOK(t, []string{"users", "enable", "pat@example.com", "--api-url", f.serve(t)})
	if len(f.posts) != 1 || f.posts[0] != "enable" || !strings.Contains(stdout, "can sign in again") {
		t.Fatalf("posts %v, stdout %q", f.posts, stdout)
	}
}
