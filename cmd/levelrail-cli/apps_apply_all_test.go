package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// applyAllServer serves apps that wait until applied. Each map is keyed by app name.
type applyAllServer struct {
	mu         sync.Mutex
	apps       []string
	waiting    map[string]bool
	applyCode  map[string]int
	rolling    map[string]bool
	unreadable map[string]bool
	stuck      map[string]bool
	keyless    bool
	posts      []string
}

func (s *applyAllServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	write := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1"), "/"), "/")
	if len(parts) == 1 {
		list := []map[string]string{}
		for _, a := range s.apps {
			list = append(list, map[string]string{"name": a})
		}
		write(list)
		return
	}
	name := parts[1]
	switch parts[2] {
	case "pending-changes":
		if s.unreadable[name] {
			http.Error(w, `{"error":"boom"}`, http.StatusInternalServerError)
			return
		}
		change := map[string]any{"kind": "env", "since": "2026-01-02T03:04:05Z"}
		if !s.keyless {
			change["keys"] = []string{"LOG"}
		}
		if !s.waiting[name] {
			write(map[string]any{"pending": false, "changes": []any{}})
			return
		}
		write(map[string]any{"pending": true, "changes": []any{change}})
	case "apply-pending":
		s.posts = append(s.posts, name)
		if code := s.applyCode[name]; code != 0 {
			w.WriteHeader(code)
			_, _ = io.WriteString(w, `{"error":"refused \u001b[31mhere"}`)
			return
		}
		s.waiting[name] = s.stuck[name]
		w.WriteHeader(http.StatusAccepted)
		write(map[string]any{})
	case "status":
		reason := "Ready"
		if s.rolling[name] {
			reason = reasonRollingOut
		}
		write(map[string]any{"conditions": []map[string]string{{"Type": "Ready", "Status": "True", "Reason": reason}}})
	default:
		http.NotFound(w, r)
	}
}

func runApplyAll(t *testing.T, s *applyAllServer, args ...string) (int, applyAllResult, string) {
	t.Helper()
	old := waitPollInterval
	waitPollInterval = time.Millisecond
	defer func() { waitPollInterval = old }()
	srv := httptest.NewServer(s)
	defer srv.Close()
	var stdout, stderr strings.Builder
	argv := append([]string{"apps", "apply", "--all", "--api-url", srv.URL, "--output", "json"}, args...)
	code := run("levelrail-cli-test", argv, &stdout, &stderr, envMap())
	var res applyAllResult
	_ = json.Unmarshal([]byte(stdout.String()), &res)
	return code, res, stderr.String()
}

func applyAllStatuses(res applyAllResult) string {
	var out []string
	for _, r := range res.Apps {
		out = append(out, r.App+"="+r.Status)
	}
	return strings.Join(out, " ")
}

func TestRun_AppsApplyAll(t *testing.T) {
	three := func() map[string]bool { return map[string]bool{"a": true, "b": true, "c": true} }
	for _, tc := range []struct {
		name  string
		srv   *applyAllServer
		args  []string
		code  int
		want  string
		posts []string
	}{
		{"nothing waiting", &applyAllServer{apps: []string{"a"}, waiting: map[string]bool{}}, nil, exitOK, "", nil},
		{"all healthy", &applyAllServer{apps: []string{"c", "a", "b"}, waiting: three()}, []string{"--yes"}, exitOK,
			"a=applied b=applied c=applied", []string{"a", "b", "c"}},
		{"second fails", &applyAllServer{apps: []string{"a", "b", "c"}, waiting: three(), applyCode: map[string]int{"b": 500}}, []string{"--yes"}, exitAPIError,
			"a=applied b=failed c=not_applied", []string{"a", "b"}},
		{"second never healthy", &applyAllServer{apps: []string{"a", "b", "c"}, waiting: three(), stuck: map[string]bool{"b": true}}, []string{"--yes", "--timeout", "50ms"}, exitDeployTimeout,
			"a=applied b=failed c=not_applied", []string{"a", "b"}},
		{"protected environment goes on", &applyAllServer{apps: []string{"a", "b"}, waiting: three(), applyCode: map[string]int{"a": 409}}, []string{"--yes"}, exitOK,
			"a=refused b=applied", []string{"a", "b"}},
		{"locked app goes on", &applyAllServer{apps: []string{"a", "b"}, waiting: three(), applyCode: map[string]int{"a": 423}}, []string{"--yes"}, exitOK,
			"a=refused b=applied", []string{"a", "b"}},
		{"denied goes on", &applyAllServer{apps: []string{"a", "b"}, waiting: three(), applyCode: map[string]int{"a": 403}}, []string{"--yes"}, exitAPIError,
			"a=denied b=applied", []string{"a", "b"}},
		{"rollout in progress is left alone", &applyAllServer{apps: []string{"a", "b"}, waiting: three(), rolling: map[string]bool{"a": true}}, []string{"--yes"}, exitOK,
			"a=in_progress b=applied", []string{"b"}},
		{"unreadable app", &applyAllServer{apps: []string{"a", "b"}, waiting: three(), unreadable: map[string]bool{"a": true}}, []string{"--yes"}, exitAPIError,
			"a=not_checked b=applied", []string{"b"}},
		{"health unconfirmable", &applyAllServer{apps: []string{"a", "b"}, waiting: three(), keyless: true}, []string{"--yes"}, exitDeployNotHealthy,
			"a=unconfirmed b=not_applied", []string{"a"}},
		{"dry run", &applyAllServer{apps: []string{"a"}, waiting: three()}, []string{"--dry-run"}, exitOK, "a=waiting", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, res, stderr := runApplyAll(t, tc.srv, tc.args...)
			if code != tc.code {
				t.Errorf("exit = %d, want %d (stderr=%q)", code, tc.code, stderr)
			}
			if got := applyAllStatuses(res); got != tc.want {
				t.Errorf("statuses = %q, want %q", got, tc.want)
			}
			if !slices.Equal(tc.srv.posts, tc.posts) {
				t.Errorf("applied = %v, want %v", tc.srv.posts, tc.posts)
			}
			if strings.Contains(stderr, "\x1b") {
				t.Errorf("stderr holds an escape: %q", stderr)
			}
		})
	}
}

func TestRun_AppsApplyAll_NoTerminalNeedsYes(t *testing.T) {
	s := &applyAllServer{apps: []string{"a"}, waiting: map[string]bool{"a": true}}
	code, _, stderr := runApplyAll(t, s)
	if code != exitValidation || !strings.Contains(stderr, "--yes") {
		t.Errorf("exit = %d, stderr = %q", code, stderr)
	}
	if len(s.posts) != 0 {
		t.Errorf("applied = %v, want none", s.posts)
	}
}

func TestRun_AppsApply_FlagUsage(t *testing.T) {
	for _, args := range [][]string{
		{"apps", "apply", "web", "--all"},
		{"apps", "apply", "web", "--yes"},
		{"apps", "apply", "web", "--dry-run"},
		{"apps", "apply"},
	} {
		var stdout, stderr strings.Builder
		if code := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); code != exitUsage {
			t.Errorf("%v: exit = %d, want %d", args, code, exitUsage)
		}
	}
}
