package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestUpdatesApplyLowRisk(t *testing.T) {
	old := updatesApplyPoll
	updatesApplyPoll = time.Millisecond
	t.Cleanup(func() { updatesApplyPoll = old })
	var upgrades, reads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/update-center":
			_, _ = w.Write([]byte(`{"classes":[{"class":"databases","items":[
				{"id":"pg","name":"pg","current":"postgres 16.10","target":"16.11","risk":"low","can_apply":true,"bulk":true},
				{"id":"old","name":"old","current":"postgres 16.1","target":"16.11","risk":"low","can_apply":true,"skip":"no successful backup in the last 26h0m0s"}]}]}`))
		case "POST /api/v1/databases/pg/upgrade-now":
			upgrades.Add(1)
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"id":"run2"}`))
		case "GET /api/v1/databases/pg/upgrades":
			// The earlier run's success must not be read as this one's.
			state := "running"
			if reads.Add(1) > 1 {
				state = "failed"
			}
			_, _ = w.Write([]byte(`{"history":[{"id":"run2","state":"` + state + `","reason":"verify"},{"id":"run1","state":"succeeded"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	run := func(args ...string) (int, string) {
		var out, errOut bytes.Buffer
		code := runUpdates("lr", append(append([]string{"apply"}, args...), "--api-url", srv.URL, "--token", "t"), &out, &errOut, func(string) (string, bool) { return "", false })
		return code, out.String() + errOut.String()
	}
	if code, out := run("--low-risk", "--dry-run"); code != 0 || upgrades.Load() != 0 || !strings.Contains(out, "skip databases/old: no successful backup") {
		t.Fatalf("dry run: code %d, upgrades %d, out %s", code, upgrades.Load(), out)
	}
	if code, out := run("--low-risk", "--yes"); code == 0 || upgrades.Load() != 1 || !strings.Contains(out, "databases/pg: failed verify") {
		t.Fatalf("apply: code %d, upgrades %d, out %s", code, upgrades.Load(), out)
	}
	if code, out := run("databases/nope", "--yes"); code == 0 || upgrades.Load() != 1 {
		t.Fatalf("unknown: code %d, out %s", code, out)
	}
}

func TestUpdatesApplyImageSkipIsNotDone(t *testing.T) {
	for result, want := range map[string]struct {
		status string
		code   int
	}{
		"redeployed with a newer image": {outcomeDone, exitOK},
		"skipped: a deploy is running":  {outcomeSkipped, 1},
		"up to date":                    {outcomeSkipped, 1},
	} {
		var seen []string
		url := actionServer(t, map[string]string{
			"GET /api/v1/update-center":               `{"classes":[{"class":"images","items":[{"id":"web","name":"web","current":"nginx:1","can_apply":true}]}]}`,
			"POST /api/v1/apps/web/auto-update/check": `{"last_result":"` + result + `"}`,
		}, &seen)
		code, out, errOut := runCLI("updates", "apply", "images/web", "--yes", "--api-url", url, "--token", "t")
		if (code == exitOK) != (want.code == exitOK) || !strings.Contains(out, "images/web: "+want.status+" "+result) {
			t.Errorf("%q: code %d out %q err %q", result, code, out, errOut)
		}
	}
}

func TestUpdatesApplyPollErrors(t *testing.T) {
	old := updatesApplyPoll
	updatesApplyPoll = time.Millisecond
	t.Cleanup(func() { updatesApplyPoll = old })
	for name, tc := range map[string]struct {
		badReads int32
		ok       bool
		posts    int32
		want     []string
	}{
		"short outage": {updatesApplyReadErrors - 1, true, 2, []string{"databases/a: done", "databases/b: done"}},
		"lost run":     {1000, false, 1, []string{"databases/a: unknown", "databases/b: not_attempted"}},
	} {
		var posts, reads atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.URL.Path == "/api/v1/update-center":
				_, _ = w.Write([]byte(`{"classes":[{"class":"databases","items":[
					{"id":"a","name":"a","current":"postgres 16.10","target":"16.11","can_apply":true,"bulk":true},
					{"id":"b","name":"b","current":"postgres 16.10","target":"16.11","can_apply":true,"bulk":true}]}]}`))
			case r.Method == http.MethodPost:
				posts.Add(1)
				_, _ = w.Write([]byte(`{"id":"run"}`))
			case strings.HasSuffix(r.URL.Path, "/upgrades"):
				if reads.Add(1) <= tc.badReads {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				_, _ = w.Write([]byte(`{"history":[{"id":"run","state":"succeeded"}]}`))
			default:
				http.NotFound(w, r)
			}
		}))
		code, out, errOut := runCLI("updates", "apply", "--low-risk", "--yes", "--api-url", srv.URL, "--token", "t")
		srv.Close()
		if (code == exitOK) != tc.ok || posts.Load() != tc.posts {
			t.Errorf("%s: code %d posts %d err %q", name, code, posts.Load(), errOut)
		}
		for _, w := range tc.want {
			if !strings.Contains(out, w) {
				t.Errorf("%s: %q missing in %q", name, w, out)
			}
		}
	}
}
