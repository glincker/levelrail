package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func gameDayServer(t *testing.T, st apiclient.GameDayStatus) (srv *httptest.Server, starts *int) {
	t.Helper()
	starts = new(int)
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			*starts++
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(apiclient.GameDayStarted{Started: true, ID: "gd-new"})
			return
		}
		_ = json.NewEncoder(w).Encode(st)
	}))
	t.Cleanup(srv.Close)
	return srv, starts
}

func TestCLI_GameDay_NextCommandUnderFailedStep(t *testing.T) {
	srv, _ := gameDayServer(t, apiclient.GameDayStatus{Report: &apiclient.GameDayReport{ID: "gd-new", State: "failed", Steps: []apiclient.GameDayStep{
		{Name: "preflight", Status: "fail", Reason: "no_backup", Detail: "no backup\x1b[31m"},
		{Name: "restore_drill", Status: "fail", Detail: "stored before reasons existed"},
	}}})
	var out, errOut strings.Builder
	if got := run("levelrail-cli-test", []string{"control-plane", "gameday", "--api-url", srv.URL}, &out, &errOut, envMap()); got != exitCheckFailed {
		t.Fatalf("exit = %d stderr = %s", got, errOut.String())
	}
	if !strings.Contains(out.String(), "next: levelrail-cli-test control-plane-backups run-now") || strings.Count(out.String(), "next:") != 1 || strings.Contains(out.String(), "\x1b") {
		t.Fatalf("output = %q", out.String())
	}
}

func TestCLI_GameDay_NeverShowsAnOlderRunAsTheNewOne(t *testing.T) {
	old := &apiclient.GameDayReport{ID: "gd-old", State: "passed"}
	for name, st := range map[string]apiclient.GameDayStatus{
		"interrupted": {Report: old, Current: &apiclient.GameDayReport{ID: "gd-new", State: "interrupted"}},
		"no result":   {Report: old},
	} {
		srv, _ := gameDayServer(t, st)
		var out, errOut strings.Builder
		if got := run("levelrail-cli-test", []string{"control-plane", "gameday", "--api-url", srv.URL}, &out, &errOut, envMap()); got == exitOK || strings.Contains(out.String(), "gd-old") {
			t.Errorf("%s: exit = %d output = %q", name, got, out.String())
		}
	}
}

func TestCLI_GameDay_HistoryStartsNothing(t *testing.T) {
	srv, starts := gameDayServer(t, apiclient.GameDayStatus{History: []apiclient.GameDayReport{{ID: "gd-2", State: "interrupted"}, {ID: "gd-1", State: "passed", MeasuredRTOSeconds: 90}}})
	stdout, _ := runCLIExpectOK(t, []string{"control-plane", "gameday", "--history", "5", "--json", "--api-url", srv.URL})
	var got gameDayHistoryResult
	if err := json.Unmarshal([]byte(stdout), &got); err != nil || len(got.Runs) != 2 {
		t.Fatalf("json = %q err %v", stdout, err)
	}
	stdout, _ = runCLIExpectOK(t, []string{"control-plane", "gameday", "--history", "5", "--api-url", srv.URL})
	if !strings.Contains(stdout, "interrupted") || !strings.Contains(stdout, "1m30s") {
		t.Fatalf("table = %q", stdout)
	}
	var out, errOut strings.Builder
	if code := run("levelrail-cli-test", []string{"control-plane", "gameday", "--history", "0", "--api-url", srv.URL}, &out, &errOut, envMap()); code != exitValidation {
		t.Fatalf("--history 0 exit = %d", code)
	}
	if *starts != 0 {
		t.Fatalf("history started %d runs", *starts)
	}
}

func TestCLI_GameDay_FindsItsRunWhileAnotherIsRunning(t *testing.T) {
	srv, _ := gameDayServer(t, apiclient.GameDayStatus{
		Running: true,
		Report:  &apiclient.GameDayReport{ID: "gd-later", State: "failed"},
		Current: &apiclient.GameDayReport{ID: "gd-latest", State: "running"},
		History: []apiclient.GameDayReport{{ID: "gd-later", State: "failed"}, {ID: "gd-new", State: "passed"}},
	})
	stdout, _ := runCLIExpectOK(t, []string{"control-plane", "gameday", "--api-url", srv.URL})
	if !strings.Contains(stdout, "gd-new: passed") || strings.Contains(stdout, "gd-late") {
		t.Fatalf("output = %q, want only the started run", stdout)
	}
}
