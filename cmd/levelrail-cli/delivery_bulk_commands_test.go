package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestDeliveryFailuresCommand(t *testing.T) {
	checkReadCommand(t, cliReadCase{"delivery-failures", []string{"delivery-failures", "--app", "web"}, "/api/v1/apps/web/delivery-failures",
		`{"total":4,"apps_in_scope":2,"truncated":true,"reasons":[{"code":"WRONG_PORT","count":4,"apps":["web","api"]}]}`,
		[]string{"4 failed deploys across 2 apps", "Truncated", "WRONG_PORT", "web, api"}})

	url, seen := routeStub(t, nil)
	if code, _, _ := runCLI("delivery-failures", "--app", "web", "--project", "p1", "--api-url", url); code == exitOK || len(seen()) != 0 {
		t.Errorf("--app with --project: exit %d, requests %v", code, seen())
	}
}

func TestInventoryCommand(t *testing.T) {
	const csv = "kind,name\napp,web\n"
	url, seen := routeStub(t, map[string]stubReply{"GET /api/v1/inventory/export": {body: csv}})
	if code, out, errOut := runCLI("inventory", "--api-url", url); code != exitOK || out != csv {
		t.Errorf("exit %d out %q stderr %q", code, out, errOut)
	}
	if code, _, _ := runCLI("inventory", "--format", "xml", "--api-url", url); code != exitValidation || len(seen()) != 1 {
		t.Errorf("bad format: exit %d, requests %v", code, seen())
	}
	bad, _ := routeStub(t, nil)
	if code, _, _ := runCLI("inventory", "--api-url", bad); code == exitOK {
		t.Error("server error exited 0")
	}
}

func TestBackupsTriggerAllReportsPartialFailure(t *testing.T) {
	url, seen := routeStub(t, map[string]stubReply{
		"GET /api/v1/databases": {body: `[{"name":"ok","backup_target_id":"t1"},{"name":"broken","backup_target_id":"t1"},` +
			`{"name":"bare"},{"name":"new","backup_target_id":"t1","provision_state":"pending"}]`},
		"POST /api/v1/databases/ok/backups":     {body: `{"id":"bkh_1"}`},
		"POST /api/v1/databases/broken/backups": {http.StatusConflict, `{"error":"already running"}`},
	})
	code, out, errOut := runCLI("backups", "trigger", "--all", "--api-url", url)
	if code != exitCheckFailed {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	for _, want := range []string{"ok: started (bkh_1)", "broken: failed", "already running", "bare: skipped (no backup target)", "new: skipped (not set up yet)"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if got := seen(); len(got) != 3 {
		t.Errorf("requests = %v, want one list and two triggers", got)
	}
	if code, _, _ = runCLI("backups", "trigger", "--all", "ok", "--api-url", url); code != exitUsage {
		t.Errorf("--all with a name: exit %d", code)
	}
}

func TestPreviewsTeardownAll(t *testing.T) {
	url, seen := routeStub(t, map[string]stubReply{
		"GET /api/v1/apps/web/previews":             {body: `[{"pr_number":1},{"pr_number":2}]`},
		"POST /api/v1/apps/web/previews/1/teardown": {status: http.StatusNoContent},
		"POST /api/v1/apps/web/previews/2/teardown": {http.StatusMultiStatus, "preview teardown partially failed: volume busy"},
	})
	code, out, errOut := runCLI("apps", "previews", "teardown", "--all", "web", "--api-url", url)
	if code != exitOK || !strings.Contains(out, "nothing was removed") || len(seen()) != 1 {
		t.Fatalf("without --yes: exit %d out %q stderr %q requests %v", code, out, errOut, seen())
	}
	code, out, errOut = runCLI("apps", "previews", "teardown", "--all", "--yes", "web", "--api-url", url)
	if code != exitCheckFailed || !strings.Contains(out, "pr #1: removed") || !strings.Contains(out, "pr #2: failed") {
		t.Errorf("with --yes: exit %d out %q stderr %q", code, out, errOut)
	}
}
