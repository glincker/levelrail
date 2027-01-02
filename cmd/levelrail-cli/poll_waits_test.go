package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/domainmove"
)

// blipServer answers the first read with 502, then body; with deny it always refuses.
func blipServer(t *testing.T, body string, deny bool) *apiclient.Client {
	t.Helper()
	reads := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reads++
		switch {
		case deny:
			w.WriteHeader(http.StatusForbidden)
		case reads == 1:
			w.WriteHeader(http.StatusBadGateway)
		default:
			_, _ = io.WriteString(w, body)
		}
	}))
	t.Cleanup(srv.Close)
	return apiclient.NewClient(srv.URL, "t")
}

func TestApplyWait_RidesOutBlipAndStopsOnRefusal(t *testing.T) {
	for name, tc := range map[string]struct {
		deny bool
		want string
	}{"blip": {false, waitStateRunning}, "refused": {true, waitStateTimeout}} {
		client := blipServer(t, `[{"name":"web","status":{"label":"Healthy","variant":"success"}}]`, tc.deny)
		on, timeout, interval := true, 30*time.Second, time.Millisecond
		start := time.Now()
		got := waitForApps(context.Background(), cliCall{client: client, jsonOut: true, stderr: io.Discard},
			&applyWaitFlags{on: &on, timeout: &timeout, interval: &interval}, envMap(), []string{"web"})
		if len(got) != 1 || got[0].State != tc.want || time.Since(start) > 10*time.Second {
			t.Fatalf("%s: %+v", name, got)
		}
		if tc.deny && !strings.Contains(got[0].Message, "403") {
			t.Errorf("%s: the read error is lost: %+v", name, got[0])
		}
	}
}

func TestWaitForHTTPS_RidesOutBlipAndStopsOnRefusal(t *testing.T) {
	old := httpsWaitPoll
	httpsWaitPoll = time.Millisecond
	t.Cleanup(func() { httpsWaitPoll = old })
	pending := httpsStatusResource{State: "pending"}
	got, err := waitForHTTPS(context.Background(), blipServer(t, `{"state":"issued"}`, false), pending, time.Minute)
	if err != nil || got.State != "issued" {
		t.Fatalf("state %q, %v", got.State, err)
	}
	if _, err := waitForHTTPS(context.Background(), blipServer(t, "", true), pending, time.Minute); err == nil {
		t.Fatal("a refusal must end the wait")
	}
}

func TestWatchMove_RidesOutBlipAndStopsOnRefusal(t *testing.T) {
	running := domainmove.Move{ID: "m1", Status: domainmove.StatusRunning}
	got, err := watchMove(context.Background(), blipServer(t, `{"id":"m1","status":"done"}`, false), running, time.Millisecond, time.Minute)
	if err != nil || got.Status != domainmove.StatusDone {
		t.Fatalf("status %q, %v", got.Status, err)
	}
	if got, err = watchMove(context.Background(), blipServer(t, "", true), running, time.Millisecond, time.Minute); err == nil || got.ID != "m1" {
		t.Fatalf("refusal: %+v, %v", got, err)
	}
}

func TestFollowJob_RidesOutBlipAndStopsOnRefusal(t *testing.T) {
	old := resumeFollowEvery
	resumeFollowEvery = time.Millisecond
	t.Cleanup(func() { resumeFollowEvery = old })
	running := apiclient.MigrationJob{ID: "j1", Running: true}
	f := resumeFlags{wait: time.Minute, jsonOut: true}
	got, err := followJob(context.Background(), blipServer(t, `{"id":"j1","running":false}`, false), running, f, io.Discard)
	if err != nil || got.Running || got.ID != "j1" {
		t.Fatalf("job %+v, %v", got, err)
	}
	if _, err := followJob(context.Background(), blipServer(t, "", true), running, f, io.Discard); err == nil {
		t.Fatal("a refusal must end the follow")
	}
}

func TestWaitForSQLRun_RidesOutBlipAndStopsOnRefusal(t *testing.T) {
	for name, tc := range map[string]struct {
		deny bool
		want int
	}{"blip": {false, exitOK}, "refused": {true, exitAPIError}} {
		call := dbAccessCall{client: blipServer(t, `[{"id":"sr_1","status":"succeeded"}]`, tc.deny),
			rest: []string{"main", "ss_1"}, jsonOut: true, stdout: io.Discard, stderr: io.Discard}
		got := waitForSQLRun(context.Background(), "cli", call, apiclient.SQLRun{ID: "sr_1", Status: sqlRunRunning}, time.Millisecond)
		if (got == exitOK) != (tc.want == exitOK) {
			t.Errorf("%s: exit = %d", name, got)
		}
	}
}

func TestWaitDeploySmoke_RidesOutBlipAndSaysWhenUnreadable(t *testing.T) {
	old := smokePollInterval
	smokePollInterval = time.Millisecond
	t.Cleanup(func() { smokePollInterval = old })
	client := blipServer(t, `{"deploy_id":"dep_1","state":"passed"}`, false)
	got := deploySmokeResult(context.Background(), client, "web", "dep_1", time.Minute)
	if got == nil || got.State != "passed" {
		t.Fatalf("after a blip: %+v", got)
	}
	got = deploySmokeResult(context.Background(), blipServer(t, "", true), "web", "dep_1", time.Minute)
	if got == nil || got.State != smokeStateUnreadable {
		t.Fatalf("refused: %+v", got)
	}
	var out strings.Builder
	printWaitSmoke(&out, "web", *got)
	if !strings.Contains(out.String(), "smoke result could not be read") {
		t.Errorf("output = %q", out.String())
	}
}
