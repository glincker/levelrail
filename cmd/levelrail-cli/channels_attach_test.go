package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

const attachHookURL = "https://hooks.example.test/services/placeholder"

type attachFake struct {
	mu       sync.Mutex
	channel  notificationChannelResource
	apps     []apiclient.AppResource
	targets  map[string][]apiclient.DeployNotifyTargetResource
	testCode int
	creates  map[string]int
	// createCode answers a create with this status; "lands" saves the target anyway.
	createCode map[string]int
	lands      map[string]bool
	tests      int
}

func (f *attachFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fail := func(code int) {
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "server said no to " + attachHookURL})
	}
	app, isTarget := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/api/v1/apps/"), "/deploy-notify-targets")
	switch {
	case r.URL.Path == "/api/v1/notification-channels":
		_ = json.NewEncoder(w).Encode([]notificationChannelResource{f.channel})
	case strings.HasSuffix(r.URL.Path, "/test"):
		f.tests++
		if f.testCode != 0 {
			fail(f.testCode)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	case r.URL.Path == "/api/v1/apps":
		_ = json.NewEncoder(w).Encode(f.apps)
	case isTarget && r.Method == http.MethodGet:
		if app == "unreadable" {
			fail(http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(f.targets[app])
	case isTarget && r.Method == http.MethodPost:
		f.creates[app]++
		code := f.createCode[app]
		if code == 0 || f.lands[app] {
			f.targets[app] = append(f.targets[app], apiclient.DeployNotifyTargetResource{ChannelID: f.channel.ID, Enabled: true})
		}
		if code != 0 {
			fail(code)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(f.targets[app][len(f.targets[app])-1])
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func newAttachFake(names ...string) *attachFake {
	f := &attachFake{
		channel: notificationChannelResource{ID: "chn_1", Name: "team", Kind: "slack", NotifyURL: attachHookURL, Enabled: true},
		targets: map[string][]apiclient.DeployNotifyTargetResource{},
		creates: map[string]int{}, createCode: map[string]int{}, lands: map[string]bool{},
	}
	for _, n := range names {
		f.apps = append(f.apps, apiclient.AppResource{Name: n})
	}
	return f
}

func runAttach(t *testing.T, f *attachFake, args ...string) (int, string, string) {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	var out, errOut bytes.Buffer
	full := append([]string{"channels", "attach"}, args...)
	full = append(full, "--api-url", srv.URL, "--token", "test-token")
	code := run("levelrail-cli", full, &out, &errOut, func(string) (string, bool) { return "", false })
	if strings.Contains(out.String()+errOut.String(), "hooks.example.test") {
		t.Errorf("channel address leaked:\n%s%s", out.String(), errOut.String())
	}
	return code, out.String(), errOut.String()
}

func attachStatuses(t *testing.T, stdout string) map[string]string {
	t.Helper()
	var res attachResult
	if err := json.Unmarshal([]byte(stdout), &res); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, stdout)
	}
	got := map[string]string{}
	for _, r := range res.Apps {
		got[r.App] = r.Status
	}
	return got
}

func checkStatuses(t *testing.T, stdout string, want map[string]string) {
	t.Helper()
	got := attachStatuses(t, stdout)
	if len(got) != len(want) {
		t.Errorf("got %v, want %v", got, want)
	}
	for app, status := range want {
		if got[app] != status {
			t.Errorf("%s = %q, want %q", app, got[app], status)
		}
	}
}

func TestChannelsAttachMixedAppsThenRepeat(t *testing.T) {
	f := newAttachFake("new", "has", "off", "unreadable", "refused", "lost", "vague", "web-pr-3")
	f.targets["new"] = []apiclient.DeployNotifyTargetResource{{ChannelID: "chn_other", Enabled: true}}
	f.targets["has"] = []apiclient.DeployNotifyTargetResource{{ChannelID: "chn_1", Enabled: true}}
	f.targets["off"] = []apiclient.DeployNotifyTargetResource{{ChannelID: "chn_1"}}
	f.createCode["refused"] = http.StatusBadRequest
	f.createCode["lost"], f.lands["lost"] = http.StatusBadGateway, true
	f.createCode["vague"] = http.StatusBadGateway

	code, out, _ := runAttach(t, f, "team", "--all", "--yes", "--json")
	if code != exitAPIError {
		t.Errorf("exit = %d, want %d", code, exitAPIError)
	}
	checkStatuses(t, out, map[string]string{
		"new": attachAdded, "has": attachAlreadyThere, "off": attachSwitchedOff, "unreadable": attachNotChecked,
		"refused": attachRefused, "lost": attachAdded, "vague": attachUnclear,
	})
	if len(f.targets["new"]) != 2 || f.creates["has"]+f.creates["off"]+f.creates["unreadable"] != 0 || f.creates["vague"] != 1 {
		t.Errorf("targets %v, creates %v", f.targets, f.creates)
	}

	_, out, _ = runAttach(t, f, "chn_1", "--app", "new", "--app", "lost", "--yes", "--json")
	checkStatuses(t, out, map[string]string{"new": attachAlreadyThere, "lost": attachAlreadyThere})
	if f.creates["new"] != 1 || f.creates["lost"] != 1 || f.tests != 1 {
		t.Errorf("second run changed something: creates %v, tests %d", f.creates, f.tests)
	}
}

func TestChannelsAttachRefusals(t *testing.T) {
	tests := []struct {
		name  string
		setup func(*attachFake)
		args  []string
		code  int
		tests int
	}{
		{"no terminal without yes", func(*attachFake) {}, []string{"team", "--all"}, exitValidation, 0},
		{"dry run", func(*attachFake) {}, []string{"team", "--all", "--dry-run"}, exitOK, 0},
		{"unknown channel", func(*attachFake) {}, []string{"nope", "--all", "--yes"}, exitValidation, 0},
		{"switched off channel", func(f *attachFake) { f.channel.Enabled = false }, []string{"team", "--all", "--yes"}, exitValidation, 0},
		{"failing test message", func(f *attachFake) { f.testCode = http.StatusBadGateway }, []string{"team", "--all", "--yes"}, exitAPIError, 1},
		{"two selectors", func(*attachFake) {}, []string{"team", "--all", "--app", "a", "--yes"}, exitValidation, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := newAttachFake("a", "b")
			tc.setup(f)
			code, _, errOut := runAttach(t, f, tc.args...)
			if code != tc.code {
				t.Errorf("exit = %d, want %d: %s", code, tc.code, errOut)
			}
			if len(f.creates) != 0 || f.tests != tc.tests {
				t.Errorf("creates %v, tests %d", f.creates, f.tests)
			}
		})
	}
}

func TestChannelsAttachProjectChannelAndStop(t *testing.T) {
	f := newAttachFake("a", "b", "c")
	f.channel.ProjectID = "prj_1"
	f.apps[0].ProjectID, f.apps[1].ProjectID = "prj_1", "prj_1"
	f.createCode["a"] = http.StatusUnauthorized

	code, out, _ := runAttach(t, f, "team", "--all", "--yes", "--json")
	if code != exitAPIError {
		t.Errorf("exit = %d, want %d", code, exitAPIError)
	}
	checkStatuses(t, out, map[string]string{"a": attachRefused, "b": attachNotTried, "c": attachOtherProject})
	if f.creates["b"] != 0 {
		t.Errorf("kept going after 401: %v", f.creates)
	}
}
