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

type tuFake struct {
	srv    *httptest.Server
	posts  []apiclient.TemplateUpgradeBulkRequest
	status int
	apply  apiclient.TemplateUpgradeBulkResponse
	errOut string
}

func newTUFake(t *testing.T) *tuFake {
	t.Helper()
	f := &tuFake{status: http.StatusOK}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/template-upgrades":
			_ = json.NewEncoder(w).Encode(apiclient.TemplateUpgradeFleet{Apps: []apiclient.TemplateUpgradeFleetItem{
				{AppID: "blog", TemplateID: "ghost", FromVersion: "5.1", ToVersion: "5.2", Risk: "low", Automatic: true, BulkEligible: true},
				{AppID: "db-admin", TemplateID: "pgadmin", FromVersion: "8", ToVersion: "9", Risk: "high", Automatic: false},
			}})
		case "POST /api/v1/template-upgrades/bulk":
			var req apiclient.TemplateUpgradeBulkRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			f.posts = append(f.posts, req)
			if f.errOut != "" {
				w.WriteHeader(f.status)
				_, _ = w.Write([]byte(f.errOut))
				return
			}
			if req.DryRun != nil && !*req.DryRun {
				_ = json.NewEncoder(w).Encode(f.apply)
				return
			}
			_ = json.NewEncoder(w).Encode(apiclient.TemplateUpgradeBulkResponse{DryRun: true, ConfirmToken: "tok123", MaxApps: 10, Results: []apiclient.TemplateUpgradeBulkResult{
				{AppID: "blog", FromVersion: "5.1", ToVersion: "5.2", Risk: "low", Status: "planned"},
				{AppID: "db-admin", Status: "skipped", Message: "not low risk: upgrade this app on its own"},
			}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *tuFake) run(args ...string) (int, string, string) {
	var o, e bytes.Buffer
	full := append([]string{"apps", "template-upgrade"}, args...)
	full = append(full, "--api-url", f.srv.URL)
	code := run("levelrail-cli-test", full, &o, &e, envMap())
	return code, o.String(), e.String()
}

func TestTemplateUpgradeFleet_TableAndJSON(t *testing.T) {
	f := newTUFake(t)
	code, out, _ := f.run("fleet")
	if code != exitOK || !strings.Contains(out, "blog") || !strings.Contains(out, "db-admin: risk is high") || !strings.Contains(out, "2 upgradable, 1 eligible for bulk, 1 not") {
		t.Fatalf("code=%d out=%q", code, out)
	}
	for _, l := range strings.Split(out, "\n") {
		if len(l) > 80 {
			t.Fatalf("line over 80 columns: %q", l)
		}
	}
	code, out, _ = f.run("fleet", "--json")
	var got apiclient.TemplateUpgradeFleet
	if code != exitOK || json.Unmarshal([]byte(out), &got) != nil || len(got.Apps) != 2 {
		t.Fatalf("json code=%d out=%q", code, out)
	}
}

func TestTemplateUpgradeBulk_DryRunIsDefaultAndPrintsToken(t *testing.T) {
	f := newTUFake(t)
	code, out, _ := f.run("bulk", "--app", "blog")
	if code != exitOK || len(f.posts) != 1 || f.posts[0].DryRun == nil || !*f.posts[0].DryRun {
		t.Fatalf("code=%d posts=%+v", code, f.posts)
	}
	for _, want := range []string{"would upgrade", "tok123", "bulk --app blog --apply --confirm-token tok123", "nothing changed"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %q", want, out)
		}
	}
}

func TestTemplateUpgradeBulk_ApplyRequiresToken(t *testing.T) {
	f := newTUFake(t)
	code, _, errOut := f.run("bulk", "--apply", "--yes")
	if code == exitOK || len(f.posts) != 0 || !strings.Contains(errOut, "--confirm-token") || !strings.Contains(errOut, "without --apply") {
		t.Fatalf("code=%d posts=%d err=%q", code, len(f.posts), errOut)
	}
}

func TestTemplateUpgradeBulk_ApplySendsTokenAndShowsPerAppResults(t *testing.T) {
	f := newTUFake(t)
	f.apply = apiclient.TemplateUpgradeBulkResponse{MaxApps: 10, Results: []apiclient.TemplateUpgradeBulkResult{
		{AppID: "blog", FromVersion: "5.1", ToVersion: "5.2", Risk: "low", Status: "started"},
		{AppID: "db-admin", Status: "skipped", Message: "not low risk"},
	}}
	code, out, _ := f.run("bulk", "--apply", "--confirm-token", "tok123", "--yes")
	if code != exitOK || len(f.posts) != 1 || f.posts[0].ConfirmToken != "tok123" || f.posts[0].DryRun == nil || *f.posts[0].DryRun {
		t.Fatalf("code=%d posts=%+v out=%q", code, f.posts, out)
	}
	if !strings.Contains(out, "upgrade started") || !strings.Contains(out, "1 started, 1 skipped, 0 failed") {
		t.Fatalf("out=%q", out)
	}
}

func TestTemplateUpgradeBulk_FailureExitCode(t *testing.T) {
	f := newTUFake(t)
	f.apply = apiclient.TemplateUpgradeBulkResponse{Results: []apiclient.TemplateUpgradeBulkResult{
		{AppID: "blog", Status: "refused", Code: "upgrade_backup_required", Message: "no fresh backup"},
	}}
	code, out, _ := f.run("bulk", "--apply", "--confirm-token", "tok123", "--yes")
	if code != exitDeployFailed || !strings.Contains(out, "upgrade_backup_required") || !strings.Contains(out, "0 started, 0 skipped, 1 failed") {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

func TestTemplateUpgradeBulk_CapAndStaleTokenErrorsShownPlainly(t *testing.T) {
	f := newTUFake(t)
	f.status, f.errOut = http.StatusBadRequest, `{"error":"12 apps selected, the limit is 10: narrow the request with apps","code":"bulk_too_many_apps"}`
	code, _, errOut := f.run("bulk")
	if code != exitAPIError || !strings.Contains(errOut, "the limit is 10") {
		t.Fatalf("cap code=%d err=%q", code, errOut)
	}
	f.status, f.errOut = http.StatusConflict, `{"error":"confirm_token does not match the current plan","code":"bulk_confirm_required"}`
	code, _, errOut = f.run("bulk", "--apply", "--confirm-token", "old", "--yes")
	if code != exitAPIError || !strings.Contains(errOut, "does not match the current plan") {
		t.Fatalf("stale code=%d err=%q", code, errOut)
	}
	if isKnownErrorCode("bulk_confirm_required") != strings.Contains(errOut, "explain") {
		t.Fatalf("explain hint must appear exactly when the code is registered: %q", errOut)
	}
}

func TestTemplateUpgradeBulk_NoTTYApplyNeedsYes(t *testing.T) {
	f := newTUFake(t)
	code, _, errOut := f.run("bulk", "--apply", "--confirm-token", "tok123")
	if code == exitOK || len(f.posts) != 0 || !strings.Contains(errOut, "--yes") {
		t.Fatalf("code=%d posts=%d err=%q", code, len(f.posts), errOut)
	}
}

func TestTemplateUpgrade_ProtectedContextGuard(t *testing.T) {
	if isGuardedInvocation([]string{"apps", "template-upgrade", "fleet"}) {
		t.Fatal("fleet is a read and must not be guarded")
	}
	for _, a := range [][]string{
		{"apps", "template-upgrade", "bulk"},
		{"apps", "template-upgrade", "bulk", "--apply", "--confirm-token", "t"},
	} {
		if !isGuardedInvocation(a) {
			t.Fatalf("%v must be guarded, a dry run still mints the token", a)
		}
	}
}

func TestTemplateUpgrade_ServerTextSanitized(t *testing.T) {
	f := newTUFake(t)
	f.apply = apiclient.TemplateUpgradeBulkResponse{Results: []apiclient.TemplateUpgradeBulkResult{
		{AppID: "blog", Status: "refused", Message: "\x1b[31mred\x1b]0;title\x07 café\r\nforged"},
	}}
	_, out, _ := f.run("bulk", "--apply", "--confirm-token", "t", "--yes")
	for _, r := range out {
		if r != '\n' && (r < 0x20 || r > 0x7e) {
			t.Fatalf("non printable rune %q in %q", r, out)
		}
	}
	if strings.Contains(out, "title") || !strings.Contains(out, "red caf?forged") {
		t.Fatalf("out=%q", out)
	}
}
