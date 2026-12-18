package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type groupCall struct{ method, path, body string }

func groupsServer(t *testing.T, calls *[]groupCall) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/projects" {
			_, _ = io.WriteString(w, `[]`)
			return
		}
		b, _ := io.ReadAll(r.Body)
		*calls = append(*calls, groupCall{r.Method, r.URL.Path, string(b)})
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, `{"groups":[{"id":"g1","name":"web","position":0,"members":[{"kind":"app","name":"api"}]}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRun_AppsProjectsGroupsRequests(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantMethod string
		wantPath   string
		wantBody   string
	}{
		{"create", []string{"create", "p1", "edge"}, "POST", "/api/v1/projects/p1/groups", `{"name":"edge"}`},
		{"rename", []string{"rename", "p1", "web", "front"}, "PATCH", "/api/v1/projects/p1/groups/g1", `{"name":"front"}`},
		{"move", []string{"move", "p1", "g1", "2"}, "PATCH", "/api/v1/projects/p1/groups/g1", `{"position":2}`},
		{"delete", []string{"delete", "p1", "web"}, "DELETE", "/api/v1/projects/p1/groups/g1", ``},
		{"assign", []string{"assign", "p1", "web", "database", "db"}, "PUT", "/api/v1/projects/p1/groups/g1/members", `{"members":[{"kind":"app","name":"api"},{"kind":"database","name":"db"}]}`},
		{"unassign", []string{"unassign", "p1", "web", "app", "api"}, "PUT", "/api/v1/projects/p1/groups/g1/members", `{"members":[]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var calls []groupCall
			srv := groupsServer(t, &calls)
			args := append([]string{"apps", "projects", "groups"}, tt.args...)
			runCLIExpectOK(t, append(args, "--api-url", srv.URL))
			last := calls[len(calls)-1]
			if last.method != tt.wantMethod || last.path != tt.wantPath || last.body != tt.wantBody {
				t.Errorf("last call = %+v, want %s %s %s", last, tt.wantMethod, tt.wantPath, tt.wantBody)
			}
		})
	}
}

func TestRun_AppsProjectsGroupsList(t *testing.T) {
	var calls []groupCall
	srv := groupsServer(t, &calls)
	stdout, _ := runCLIExpectOK(t, []string{"apps", "projects", "groups", "list", "p1", "--api-url", srv.URL})
	if !strings.Contains(stdout, "web") || !strings.Contains(stdout, "app:api") {
		t.Errorf("stdout = %q, want group and member", stdout)
	}
}

func TestRun_AppsProjectsGroupsUsage(t *testing.T) {
	for _, args := range [][]string{
		{"create", "p1"},
		{"assign", "p1", "web", "app"},
	} {
		var stdout, stderr bytes.Buffer
		got := run("levelrail-cli-test", append([]string{"apps", "projects", "groups"}, args...), &stdout, &stderr, envMap())
		if got != exitUsage {
			t.Errorf("%v: exit = %d, want %d", args, got, exitUsage)
		}
	}
}
