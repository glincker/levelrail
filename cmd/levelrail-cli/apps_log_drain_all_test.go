package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	drainAllTestTarget = "https://logs.example.test:8088/collect/placeholder-path"
	drainAllTestSecret = "placeholder-drain-credential"
)

type drainAllFake struct {
	apps    []apiclient.AppResource
	drains  map[string]apiclient.LogDrainResource
	puts    map[string]map[string]any
	writes  int
	failing map[string]bool
	// sending reports a fresh success right after a write, as an old forwarder would.
	sending bool
	// getCode and putCode answer that app with this status.
	getCode map[string]int
	putCode map[string]int
}

func newDrainAllFake(names ...string) *drainAllFake {
	f := &drainAllFake{
		drains: map[string]apiclient.LogDrainResource{}, puts: map[string]map[string]any{},
		failing: map[string]bool{}, getCode: map[string]int{}, putCode: map[string]int{},
	}
	for _, n := range names {
		f.apps = append(f.apps, apiclient.AppResource{Name: n})
	}
	return f
}

func (f *drainAllFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	fail := func(code int) {
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "no: " + drainAllTestTarget + " " + drainAllTestSecret})
	}
	if r.URL.Path == "/api/v1/apps" {
		_ = json.NewEncoder(w).Encode(f.apps)
		return
	}
	app := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/v1/apps/"), "/log-drain")
	if r.Method == http.MethodGet {
		d, ok := f.drains[app]
		switch {
		case f.getCode[app] != 0:
			fail(f.getCode[app])
		case !ok:
			fail(http.StatusNotFound)
		default:
			_ = json.NewEncoder(w).Encode(d)
		}
		return
	}
	f.writes++
	if code := f.putCode[app]; code != 0 {
		fail(code)
		return
	}
	body := map[string]any{}
	_ = json.NewDecoder(r.Body).Decode(&body)
	f.puts[app] = body
	str := func(k string) string { s, _ := body[k].(string); return s }
	d := apiclient.LogDrainResource{AppName: app, Type: str("type"), Target: str("target"), Enabled: true, TokenSet: true}
	if f.failing[app] {
		now := time.Now()
		d.Delivery = &apiclient.LogDrainDelivery{State: "failing", LastErrorAt: &now, LastError: "refused " + drainAllTestSecret}
	}
	if f.sending {
		now := time.Now()
		d.Delivery = &apiclient.LogDrainDelivery{State: "ok", LastSuccessAt: &now}
	}
	f.drains[app] = d
	_ = json.NewEncoder(w).Encode(d)
}

func runDrainAll(t *testing.T, f *drainAllFake, args ...string) (int, string, string) {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	var out, errOut bytes.Buffer
	full := append([]string{"apps", "log-drain", "set", "--type", "splunk", "--target", drainAllTestTarget, "--token-env", "DRAIN_TOKEN", "--wait", "0s"}, args...)
	full = append(full, "--api-url", srv.URL, "--token", "test-token")
	code := run("levelrail-cli", full, &out, &errOut, func(k string) (string, bool) {
		if k == "DRAIN_TOKEN" {
			return drainAllTestSecret, true
		}
		return "", false
	})
	all := out.String() + errOut.String()
	if strings.Contains(all, drainAllTestSecret) || strings.Contains(all, "placeholder-path") {
		t.Errorf("credential or full address leaked:\n%s", all)
	}
	return code, out.String(), errOut.String()
}

func drainAllSettleFor(t *testing.T, d time.Duration) {
	t.Helper()
	was := drainAllSettle
	drainAllSettle = d
	t.Cleanup(func() { drainAllSettle = was })
}

func checkDrainAll(t *testing.T, stdout string, want map[string]string) {
	t.Helper()
	var res drainAllResult
	if err := json.Unmarshal([]byte(stdout), &res); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, stdout)
	}
	if len(res.Apps) != len(want) {
		t.Errorf("got %+v, want %v", res.Apps, want)
	}
	for _, r := range res.Apps {
		if r.Status != want[r.App] {
			t.Errorf("%s = %q, want %q", r.App, r.Status, want[r.App])
		}
	}
}

func drainAllMixed() *drainAllFake {
	f := newDrainAllFake("a-new", "b-same", "c-different", "d-paused", "e-unreadable", "web-pr-3")
	same := apiclient.LogDrainResource{Type: "splunk", Target: drainAllTestTarget, Enabled: true, TokenSet: true}
	f.drains["b-same"] = same
	f.drains["c-different"] = apiclient.LogDrainResource{Type: "http", Target: "https://old.example.test/x", Enabled: true}
	paused := same
	paused.Enabled = false
	f.drains["d-paused"] = paused
	f.getCode["e-unreadable"] = http.StatusInternalServerError
	return f
}

func TestAppsLogDrainSetAllMixedThenRepeat(t *testing.T) {
	f := drainAllMixed()
	code, out, errOut := runDrainAll(t, f, "--all", "--yes", "--json")
	if code != exitAPIError {
		t.Errorf("exit = %d, want %d: %s", code, exitAPIError, errOut)
	}
	checkDrainAll(t, out, map[string]string{
		"a-new": drainAllAdded, "b-same": drainAllAlreadyThere, "c-different": drainAllOtherDrain,
		"d-paused": drainAllSwitchedOff, "e-unreadable": drainAllNotChecked,
	})
	if f.writes != 1 || f.puts["a-new"]["token"] != drainAllTestSecret {
		t.Errorf("writes = %d, puts = %v", f.writes, f.puts)
	}

	_, _, _ = runDrainAll(t, f, "--all", "--yes")
	if f.writes != 1 {
		t.Errorf("second run wrote again: %d", f.writes)
	}

	_, out, _ = runDrainAll(t, f, "--all", "--replace", "--replace-credential", "--yes", "--json")
	checkDrainAll(t, out, map[string]string{
		"a-new": drainAllRenewed, "b-same": drainAllRenewed, "c-different": drainAllReplaced,
		"d-paused": drainAllSwitchedOff, "e-unreadable": drainAllNotChecked,
	})
	if _, ok := f.puts["d-paused"]; ok {
		t.Error("a paused drain was written")
	}
}

func TestAppsLogDrainSetAllStops(t *testing.T) {
	tests := []struct {
		name  string
		setup func(*drainAllFake)
		want  map[string]string
	}{
		{"first app failing", func(f *drainAllFake) { f.failing["a"] = true }, map[string]string{"a": drainAllAdded, "b": drainAllNotTried}},
		{"401", func(f *drainAllFake) { f.putCode["a"] = http.StatusUnauthorized }, map[string]string{"a": drainAllRefused, "b": drainAllNotTried}},
		{"429", func(f *drainAllFake) { f.putCode["a"] = http.StatusTooManyRequests }, map[string]string{"a": drainAllRefused, "b": drainAllNotTried}},
		{"unclear goes on", func(f *drainAllFake) { f.putCode["a"] = http.StatusBadGateway }, map[string]string{"a": drainAllUnclear, "b": drainAllAdded}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			drainAllSettleFor(t, 0)
			f := newDrainAllFake("a", "b")
			tc.setup(f)
			code, out, errOut := runDrainAll(t, f, "--all", "--yes", "--json")
			if code != exitAPIError {
				t.Errorf("exit = %d, want %d: %s", code, exitAPIError, errOut)
			}
			checkDrainAll(t, out, tc.want)
			if f.failing["a"] && !strings.Contains(out, "apps log-drain clear a") {
				t.Errorf("no way back in: %s", out)
			}
		})
	}
}

func TestAppsLogDrainSetAllWritesNothing(t *testing.T) {
	tests := []struct {
		name string
		args []string
		code int
	}{
		{"no terminal without yes", []string{"--all"}, exitValidation},
		{"dry run", []string{"--all", "--dry-run"}, exitOK},
		{"two selectors", []string{"--all", "--app", "a", "--yes"}, exitValidation},
		{"unknown app", []string{"--app", "nope", "--yes"}, exitAPIError},
		{"header flag on splunk", []string{"--all", "--header-value-env", "DRAIN_TOKEN", "--yes"}, exitValidation},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := newDrainAllFake("a", "b")
			code, _, errOut := runDrainAll(t, f, tc.args...)
			if code != tc.code {
				t.Errorf("exit = %d, want %d: %s", code, tc.code, errOut)
			}
			if f.writes != 0 {
				t.Errorf("writes = %d, want 0", f.writes)
			}
		})
	}
}

func TestAppsLogDrainSetAllDeliveryNeedsResync(t *testing.T) {
	for settle, want := range map[time.Duration]string{0: drainAllDeliveryOK, time.Hour: drainAllDeliveryNoData} {
		drainAllSettleFor(t, settle)
		f := newDrainAllFake("a")
		f.sending = true
		_, out, errOut := runDrainAll(t, f, "--all", "--yes", "--json")
		var res drainAllResult
		if err := json.Unmarshal([]byte(out), &res); err != nil || len(res.Apps) != 1 {
			t.Fatalf("stdout = %q, stderr = %q, err = %v", out, errOut, err)
		}
		if res.Apps[0].Delivery != want {
			t.Errorf("settle %s: delivery = %q, want %q", settle, res.Apps[0].Delivery, want)
		}
	}
}

func TestAppsLogDrainSetAllDefaultWaitOutlastsResync(t *testing.T) {
	if drainAllDefaultWait <= drainAllSettle {
		t.Errorf("default wait %s does not outlast the resync %s", drainAllDefaultWait, drainAllSettle)
	}
}

func TestAppsLogDrainSetAllRefusesCredentialInTarget(t *testing.T) {
	for _, key := range []string{"token", "api_key", "client_secret", "password", "auth", "sig", "to%6Ben"} {
		t.Run(key, func(t *testing.T) {
			f := newDrainAllFake("a")
			code, out, errOut := runDrainAll(t, f, "--all", "--yes", "--target", "https://logs.example.test/in?v=1&"+key+"=placeholder-query-value")
			if code != exitValidation || f.writes != 0 {
				t.Errorf("exit = %d, writes = %d: %s", code, f.writes, errOut)
			}
			if strings.Contains(out+errOut, "placeholder-query-value") {
				t.Errorf("query value leaked: %s%s", out, errOut)
			}
		})
	}
}
