package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestMaintenanceCreate_SilenceSendsAKey(t *testing.T) {
	var key, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		key, body = r.Header.Get("Idempotency-Key"), string(b)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(apiclient.ScheduledMaintenanceResource{ID: "mw_1", Title: "Upgrade"})
	}))
	t.Cleanup(srv.Close)
	for _, args := range [][]string{
		{"maintenance", "create", "--title", "Upgrade", "--start", "2030-01-01T02:00:00Z", "--duration", "1h", "--silence-alerts"},
		{"maintenance", "start", "--for", "1h", "--silence-alerts"},
	} {
		key, body = "", ""
		if code, out, errOut := runIaC(append(args, "--api-url", srv.URL, "--token", "t"), map[string]string{"CI_PIPELINE_ID": "7"}); code != exitOK {
			t.Fatalf("exit = %d (%q %q)", code, out, errOut)
		}
		if key == "" || !strings.Contains(body, `"silence_alerts":true`) {
			t.Errorf("%v sent key %q and body %s", args, key, body)
		}
	}
}

func TestMaintenanceExtend_SendsAbsoluteEnd(t *testing.T) {
	end := time.Date(2030, 1, 1, 3, 0, 0, 0, time.UTC)
	quiet := true
	window := apiclient.ScheduledMaintenanceResource{ID: "mw_1", EndsAt: end, State: "active", Freeze: true, SilenceAlerts: &quiet}
	var sent apiclient.ChangeScheduledMaintenanceRequest
	patches := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode([]apiclient.ScheduledMaintenanceResource{window, {ID: "mw_old", State: "ended"}})
			return
		}
		patches++
		_ = json.NewDecoder(r.Body).Decode(&sent)
		changed := window
		changed.EndsAt = *sent.EndsAt
		_ = json.NewEncoder(w).Encode(changed)
	}))
	t.Cleanup(srv.Close)
	stdout, _ := runCLIExpectOK(t, []string{"maintenance", "extend", "mw_1", "--by", "30m", "--api-url", srv.URL})
	if sent.EndsAt == nil || !sent.EndsAt.Equal(end.Add(30*time.Minute)) || !strings.Contains(stdout, "deploys stay held") {
		t.Fatalf("sent = %+v, stdout = %q", sent, stdout)
	}
	runCLIExpectValidationError(t, []string{"maintenance", "extend", "mw_1", "--api-url", srv.URL})
	runCLIExpectValidationError(t, []string{"maintenance", "extend", "mw_old", "--by", "30m", "--api-url", srv.URL})
	if patches != 1 {
		t.Fatalf("patches = %d, want 1", patches)
	}
}

func TestMaintenanceEnd(t *testing.T) {
	srv, rec := recordingServer(t, http.StatusOK, apiclient.ScheduledMaintenanceResource{ID: "mw_1", Notice: "failed"})
	stdout, _ := runCLIExpectOK(t, []string{"maintenance", "end", "mw_1", "--notify", "--api-url", srv.URL})
	if rec.method != http.MethodPost || rec.path != "/api/v1/scheduled-maintenance/mw_1/end" || !strings.Contains(rec.body, `"notify":true`) {
		t.Errorf("call = %+v", rec)
	}
	if !strings.Contains(stdout, "no notification channel took the notice") {
		t.Errorf("stdout = %q", stdout)
	}
}

func TestMaintenancePlan_JSONIsOneDocument(t *testing.T) {
	plan := apiclient.MaintenancePlan{Quiet: []apiclient.MaintenanceKindGroup{{Group: "down", Kinds: []string{"app_unhealthy"}}}, Apps: []string{"web"},
		Scheduled: []apiclient.MaintenancePlanEntry{{Kind: "task", Targets: []string{"web"}, Command: "levelrail-cli jobs pause web sync"}}}
	srv, _ := recordingServer(t, http.StatusOK, plan)
	args := []string{"maintenance", "plan", "--start", "2030-01-01T02:00:00Z", "--duration", "1h", "--api-url", srv.URL}
	stdout, _ := runCLIExpectOK(t, args)
	if !strings.Contains(stdout, "jobs pause web sync") || !strings.Contains(stdout, "app_unhealthy") {
		t.Errorf("stdout = %q", stdout)
	}
	stdout, _ = runCLIExpectOK(t, append(args, "--json"))
	var got apiclient.MaintenancePlan
	if err := json.Unmarshal([]byte(stdout), &got); err != nil || len(got.Scheduled) != 1 {
		t.Errorf("json = %q (%v)", stdout, err)
	}
	runCLIExpectValidationError(t, []string{"maintenance", "plan", "--start", "2030-01-01T02:00:00Z", "--api-url", srv.URL})
}
