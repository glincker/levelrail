package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runPreviewDomainCLI(t *testing.T, h http.HandlerFunc, args ...string) (int, string, string) {
	t.Helper()
	srv := httptest.NewServer(h)
	defer srv.Close()
	var stdout, stderr bytes.Buffer
	full := append([]string{"domains", "preview-domain"}, args...)
	full = append(full, "--api-url", srv.URL)
	code := run("levelrail-cli-test", full, &stdout, &stderr, envMap())
	return code, stdout.String(), stderr.String()
}

func writePD(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func TestPreviewDomainStatusHumanAndJSON(t *testing.T) {
	st := apiclient.PreviewDomainStatus{Domain: "p.example.com", Enabled: true, ZoneFound: true, Zone: "example.com", Provider: "cloudflare",
		WildcardRecord: true, RecordValue: "10.0.0.5", Certificate: "pending", PrivateTarget: true, PrivateIPMode: "warn", NextActions: []string{"wait for the certificate"}}
	h := func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/settings/previews/domain/status" {
			t.Errorf("got %s %s", r.Method, r.URL.Path)
		}
		writePD(w, 200, st)
	}
	code, out, errOut := runPreviewDomainCLI(t, h, "status")
	if code != exitOK {
		t.Fatalf("exit %d stderr=%q", code, errOut)
	}
	for _, want := range []string{"p.example.com", "private address", "next:         wait for the certificate", "pending"} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout missing %q: %q", want, out)
		}
	}
	code, out, _ = runPreviewDomainCLI(t, h, "status", "--json")
	var got apiclient.PreviewDomainStatus
	if code != exitOK || json.Unmarshal([]byte(out), &got) != nil || got.Domain != "p.example.com" || !got.PrivateTarget {
		t.Errorf("json output = %q (exit %d)", out, code)
	}
}

func TestPreviewDomainSetDryRunAndConfirm(t *testing.T) {
	var body map[string]any
	h := func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		confirm, _ := body["confirm"].(bool)
		writePD(w, 200, apiclient.PreviewDomainSetup{DryRun: !confirm, Enabled: confirm, Domain: "p.example.com",
			DNS: apiclient.DomainDNSResult{DNS: "planned", Record: &apiclient.DNSRecordResource{Type: "A", Name: "*.p.example.com", Value: "1.2.3.4"}}})
	}
	code, out, errOut := runPreviewDomainCLI(t, h, "set", "p.example.com")
	if code != exitOK || body["confirm"] != false || body["domain"] != "p.example.com" || !strings.Contains(out, "pass --confirm") {
		t.Fatalf("dry run: exit %d body=%v out=%q err=%q", code, body, out, errOut)
	}
	code, out, _ = runPreviewDomainCLI(t, h, "set", "p.example.com", "--confirm", "--replace")
	if code != exitOK || body["confirm"] != true || body["replace"] != true || !strings.Contains(out, "enabled") {
		t.Fatalf("confirm: exit %d body=%v out=%q", code, body, out)
	}
}

func TestPreviewDomainSetConflict(t *testing.T) {
	h := func(w http.ResponseWriter, _ *http.Request) {
		writePD(w, 409, apiclient.PreviewDomainSetup{Domain: "p.example.com",
			DNS: apiclient.DomainDNSResult{DNS: "conflict", Message: "different record", Replaced: []apiclient.DNSRecordResource{{Type: "A", Name: "*.p.example.com", Value: "9.9.9.9"}}}})
	}
	code, out, errOut := runPreviewDomainCLI(t, h, "set", "p.example.com", "--confirm")
	if code == exitOK || out != "" || !strings.Contains(errOut, "9.9.9.9") || !strings.Contains(errOut, "--replace") {
		t.Fatalf("exit %d out=%q err=%q", code, out, errOut)
	}
}

func TestPreviewDomainSetMissingArgument(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run("levelrail-cli-test", []string{"domains", "preview-domain", "set"}, &stdout, &stderr, envMap()); code != exitUsage {
		t.Fatalf("exit %d, want %d", code, exitUsage)
	}
}

func TestPreviewDomainAPIErrorPassthrough(t *testing.T) {
	h := func(w http.ResponseWriter, _ *http.Request) {
		writePD(w, 422, map[string]string{"error": "no zone for that domain"})
	}
	code, _, errOut := runPreviewDomainCLI(t, h, "set", "p.example.com")
	if code == exitOK || !strings.Contains(errOut, "no zone for that domain") {
		t.Fatalf("exit %d err=%q", code, errOut)
	}
}

func TestPreviewDomainClearDryRunAndConfirm(t *testing.T) {
	var deletes int
	h := func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			deletes++
			writePD(w, 200, apiclient.PreviewDomainDisable{Disabled: true, Domain: "p.example.com", Removed: []apiclient.DomainDNSResult{{Domain: "*.p.example.com", DNS: "removed"}}})
			return
		}
		writePD(w, 200, apiclient.PreviewDomainStatus{Domain: "p.example.com", Enabled: true, WildcardRecord: true})
	}
	code, out, _ := runPreviewDomainCLI(t, h, "clear")
	if code != exitOK || deletes != 0 || !strings.Contains(out, "--confirm") {
		t.Fatalf("dry run: exit %d deletes=%d out=%q", code, deletes, out)
	}
	code, out, _ = runPreviewDomainCLI(t, h, "clear", "--confirm")
	if code != exitOK || deletes != 1 || !strings.Contains(out, "disabled") {
		t.Fatalf("confirm: exit %d deletes=%d out=%q", code, deletes, out)
	}
}

func TestPreviewDomainCheckExitCodes(t *testing.T) {
	cases := []struct {
		name     string
		res      apiclient.PreviewDomainCheck
		wantCode int
		wantOut  string
	}{
		{"all ok", apiclient.PreviewDomainCheck{Domain: "p.example.com", OK: true, Steps: []apiclient.PreviewDomainCheckStep{{ID: "token", Status: "ok", Reason: "the token is valid and active"}}}, exitOK, "ok       token"},
		{"failed step", apiclient.PreviewDomainCheck{Domain: "p.example.com", Steps: []apiclient.PreviewDomainCheckStep{
			{ID: "dns_edit", Status: "failed", Reason: "missing", NextAction: "edit the token"},
			{ID: "zone", Status: "skipped", Reason: "earlier step failed"},
		}}, exitCheckFailed, "next: edit the token"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/api/v1/settings/previews/domain/check" {
					t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
				}
				writePD(w, 200, tc.res)
			}
			code, out, _ := runPreviewDomainCLI(t, h, "check", "p.example.com")
			if code != tc.wantCode || !strings.Contains(out, tc.wantOut) {
				t.Fatalf("exit %d out=%q", code, out)
			}
		})
	}
	code, out, _ := runPreviewDomainCLI(t, func(w http.ResponseWriter, _ *http.Request) {
		writePD(w, 200, apiclient.PreviewDomainCheck{OK: true, Steps: []apiclient.PreviewDomainCheckStep{}})
	}, "check", "p.example.com", "--json")
	if code != exitOK || !strings.Contains(out, `"ok": true`) && !strings.Contains(out, `"ok":true`) {
		t.Fatalf("json exit %d out=%q", code, out)
	}
}
