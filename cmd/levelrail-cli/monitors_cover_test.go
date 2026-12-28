package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/cutoververify"
)

type coverFake struct {
	monitors []apiclient.Monitor
	max      int
	creates  int
}

func (f *coverFake) start(t *testing.T) *httptest.Server {
	t.Helper()
	domain := func(name string, edit func(*apiclient.DomainResource)) apiclient.DomainResource {
		d := apiclient.DomainResource{Domain: name, ReachableURL: "https://" + name}
		if edit != nil {
			edit(&d)
		}
		return d
	}
	domains := []apiclient.DomainResource{
		domain("covered.example.com", nil),
		domain("new.example.com", nil),
		domain("next.example.com", nil),
		domain("private.example.com", nil),
		domain("login.example.com", nil),
		domain("basic.example.com", func(d *apiclient.DomainResource) { d.HasBasicAuth = true }),
		domain("auto.example.com", func(d *apiclient.DomainResource) { d.Automatic = true }),
		domain("*.example.com", nil),
		domain("pr.example.com", func(d *apiclient.DomainResource) { d.Preview = true }),
		domain("maint.example.com", func(d *apiclient.DomainResource) { d.MaintenanceEnabled = true }),
		domain("down.example.com", func(d *apiclient.DomainResource) { d.ReachableURL, d.ReachableReason = "", "stopped" }),
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		reply := func(status int, v any) {
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(v)
		}
		switch {
		case r.URL.Path == "/api/v1/domains":
			reply(http.StatusOK, domains)
		case strings.HasSuffix(r.URL.Path, "/verify"):
			line := cutoververify.Line{ID: cutoververify.LineResponse, Verdict: cutoververify.Pass, Detail: "status 200, first byte in 5 ms"}
			if strings.Contains(r.URL.Path, "login.") {
				line.Verdict, line.Detail = cutoververify.Warn, "status 401, first byte in 5 ms"
			}
			reply(http.StatusOK, apiclient.DomainVerifyReport{Lines: []cutoververify.Line{line}})
		case r.Method == http.MethodGet:
			reply(http.StatusOK, f.monitors)
		default:
			var m apiclient.Monitor
			_ = json.NewDecoder(r.Body).Decode(&m)
			f.creates++
			switch {
			case strings.Contains(m.URL, "private."):
				reply(http.StatusBadRequest, map[string]string{"error": "url target refused"})
			case f.max > 0 && len(f.monitors) >= f.max:
				reply(http.StatusConflict, map[string]string{"error": "at most 2 monitors"})
			default:
				m.ID = "mon_" + m.Name
				f.monitors = append(f.monitors, m)
				reply(http.StatusCreated, m)
			}
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func handMade() []apiclient.Monitor {
	return []apiclient.Monitor{{ID: "mon_1", Name: "mine", Kind: "http", URL: "HTTPS://Covered.example.com:443/health"}}
}

func TestMonitorsCover_DryRunDetects(t *testing.T) {
	f := &coverFake{monitors: handMade()}
	srv := f.start(t)
	stdout, _ := runCLIExpectOK(t, []string{"monitors", "cover", "--dry-run", "--json", "--api-url", srv.URL})
	var got coverReport
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatal(err)
	}
	var missing []string
	for _, i := range got.Missing {
		missing = append(missing, i.Domain)
	}
	if strings.Join(missing, ",") != "new.example.com,next.example.com,private.example.com" || f.creates != 0 {
		t.Fatalf("missing = %v, creates = %d", missing, f.creates)
	}
	reasons := map[string]coverItem{}
	for _, i := range got.Skipped {
		reasons[i.Domain] = i
	}
	for name, want := range map[string]string{"auto.example.com": "automatic", "*.example.com": "wildcard", "maint.example.com": "maintenance",
		"down.example.com": "stopped", "pr.example.com": "preview", "basic.example.com": "401", "login.example.com": "401"} {
		if !strings.Contains(reasons[name].Reason, want) {
			t.Errorf("%s reason = %q, want %q", name, reasons[name].Reason, want)
		}
	}
	if !strings.HasSuffix(reasons["login.example.com"].Command, "--url https://login.example.com --expect 401") {
		t.Errorf("command = %q", reasons["login.example.com"].Command)
	}
}

func TestMonitorsCover_CreatesOnceAndRefusesWithoutYes(t *testing.T) {
	f := &coverFake{monitors: handMade()}
	srv := f.start(t)
	var out, errb bytes.Buffer
	if code := run("levelrail-cli-test", []string{"monitors", "cover", "--no-input", "--api-url", srv.URL}, &out, &errb, envMap()); code != exitValidation || f.creates != 0 {
		t.Fatalf("without --yes: code = %d, creates = %d, stderr = %q", code, f.creates, errb.String())
	}
	out.Reset()
	if code := run("levelrail-cli-test", []string{"monitors", "cover", "--yes", "--api-url", srv.URL}, &out, &errb, envMap()); code != exitCheckFailed || len(f.monitors) != 3 {
		t.Fatalf("code = %d, monitors = %d, stdout = %q", code, len(f.monitors), out.String())
	}
	if !strings.Contains(out.String(), "url target refused") {
		t.Errorf("stdout = %q", out.String())
	}
	f.creates = 0
	run("levelrail-cli-test", []string{"monitors", "cover", "--yes", "--api-url", srv.URL}, &out, &errb, envMap())
	if len(f.monitors) != 3 || f.creates != 1 {
		t.Errorf("rerun: monitors = %d, creates = %d (only the refused one retries)", len(f.monitors), f.creates)
	}
}

func TestMonitorsCover_StopsAtLimit(t *testing.T) {
	f := &coverFake{monitors: handMade(), max: 2}
	srv := f.start(t)
	var out, errb bytes.Buffer
	code := run("levelrail-cli-test", []string{"monitors", "cover", "--yes", "--api-url", srv.URL}, &out, &errb, envMap())
	if code != exitCheckFailed || f.creates != 2 || !strings.Contains(out.String(), "2 domains left") {
		t.Errorf("code = %d, creates = %d, stdout = %q", code, f.creates, out.String())
	}
}

func TestMonitorsCover_MonitorsOff(t *testing.T) {
	srv, _ := recordingServer(t, http.StatusNotFound, map[string]string{"error": "not found"})
	stderr := runCLIExpectAPIError(t, []string{"monitors", "cover", "--api-url", srv.URL})
	if !strings.Contains(stderr, "settings runtime set monitors.enabled true") {
		t.Errorf("stderr = %q", stderr)
	}
}
