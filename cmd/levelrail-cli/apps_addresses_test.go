package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestAddressFixNote(t *testing.T) {
	for want, item := range map[string]apiclient.AppAddressFixItem{
		"rebuild may be needed":                                  {Status: "rebuild_maybe"},
		"another app may be the cause: see private-networks map": {Status: "failed", Reason: "rule_not_applied"},
	} {
		if got := addressFixNote(item); !strings.Contains(got, want) {
			t.Errorf("note for %+v = %q, want %q", item, got, want)
		}
	}
}

func TestAppsAddresses_LockedAppDoesNotStopTheRest(t *testing.T) {
	var applied, sent []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			writeJSONResp(w, http.StatusOK, apiclient.AppAddressList{Findings: []apiclient.AppAddressFinding{
				{ID: "f1", App: "locked", Key: "API_URL", Fixable: true},
				{ID: "f2", App: "web", Key: "API_URL", Fixable: true},
				{ID: "f3", App: "web", Key: "OTHER_URL", NoFix: "check_first"},
			}})
			return
		}
		app := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/v1/apps/"), "/addresses/fix")
		var req apiclient.AppAddressFixRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.DryRun == nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		sent = append(sent, req.IDs...)
		status := "planned"
		if !*req.DryRun {
			if app == "locked" {
				writeJSONResp(w, http.StatusLocked, map[string]string{"error": "app is protected"})
				return
			}
			applied, status = append(applied, app), "rebuild_required"
		}
		writeJSONResp(w, http.StatusOK, apiclient.AppAddressFixResult{App: app, DryRun: *req.DryRun, PlanHash: "h", RebuildRequired: true,
			Items: []apiclient.AppAddressFixItem{{Finding: apiclient.AppAddressFinding{ID: req.IDs[0], App: app, Key: "API_URL"}, Status: status}}})
	}))
	t.Cleanup(srv.Close)

	var out, errb bytes.Buffer
	code := run("levelrail-cli", []string{"apps", "addresses", "--fix", "--yes", "--api-url", srv.URL, "--token", "t"}, &out, &errb, envMap())
	if code != exitCheckFailed || !slices.Equal(applied, []string{"web"}) || slices.Contains(sent, "f3") {
		t.Fatalf("exit %d, applied %v, sent %v\n%s%s", code, applied, sent, out.String(), errb.String())
	}
	for _, want := range []string{"locked: not fixed", "web needs a rebuild", "1 left alone"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output misses %q:\n%s", want, out.String())
		}
	}
}

func TestStatusGuidance_AddressCheckSaysWhy(t *testing.T) {
	msg := "token lacks the required ability (needs root): the connection check runs probes inside the calling app's container"
	why, next, ok := statusGuidance("lrail", &apiError{StatusCode: 403, Message: msg}, "")
	if !ok || !strings.Contains(why, "needs root") || len(next) != 2 || !strings.Contains(next[0], "--check") {
		t.Fatalf("why=%q next=%v", why, next)
	}
}
