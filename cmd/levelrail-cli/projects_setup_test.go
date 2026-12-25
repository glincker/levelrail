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

type psetFake struct {
	quotas    map[string]apiclient.QuotaLimits
	protected map[string]bool
	// putCode answers every quota write, without storing it.
	putCode int
	writes  []string
	hooks   map[string]string
	// registerState is what a registration leaves behind, per app.
	registerState map[string]string
	// broken is an app whose git source cannot be read.
	broken string
	// patchCode answers every protection write, without storing it.
	patchCode int
	defaults  map[string]string
}

func newPsetFake() *psetFake {
	return &psetFake{
		quotas: map[string]apiclient.QuotaLimits{
			"projects/from": {MaxApps: 10, MaxMemoryMB: 1024},
			"projects/to":   {MaxApps: 5, MaxMemoryMB: 4096},
		},
		protected:     map[string]bool{"from-prod": false, "to-prod": true, "from-stage": true, "to-stage": false},
		hooks:         map[string]string{"web": "missing", "api": "failed", "ok": "registered"},
		registerState: map[string]string{"web": "registered", "api": "failed"},
		defaults:      map[string]string{},
	}
}

func (f *psetFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v1/"), "/")
	path := strings.Join(parts, "/")
	enc := json.NewEncoder(w)
	if r.Method != http.MethodGet {
		f.writes = append(f.writes, r.Method+" "+path)
	}
	switch {
	case path == "projects":
		_ = enc.Encode([]apiclient.ProjectResource{{ID: "from", Name: "from"}, {ID: "to", Name: "to"}})
	case len(parts) == 2 && parts[0] == "projects":
		_ = enc.Encode(apiclient.ProjectResource{ID: parts[1], Name: parts[1], DefaultEnvironmentID: f.defaults[parts[1]]})
	case strings.HasSuffix(path, "/quota"):
		key := parts[0] + "/" + parts[1]
		if r.Method == http.MethodPut {
			if f.putCode != 0 {
				w.WriteHeader(f.putCode)
				return
			}
			var l apiclient.QuotaLimits
			_ = json.NewDecoder(r.Body).Decode(&l)
			f.quotas[key] = l
		}
		// The instance default is 20 apps, everything else is unlimited.
		res := apiclient.QuotaResource{Limits: f.quotas[key], Effective: f.quotas[key]}
		if res.Effective.MaxApps == 0 {
			res.Effective.MaxApps = 20
		}
		if key == "projects/to" {
			res.Usage.Apps = 12
		}
		_ = enc.Encode(res)
	case strings.HasSuffix(path, "/environments"):
		id := parts[1]
		_ = enc.Encode([]apiclient.EnvironmentResource{
			{ID: id + "-prod", Name: "prod", Kind: "production", Protected: f.protected[id+"-prod"]},
			{ID: id + "-stage", Name: "stage", Protected: f.protected[id+"-stage"]},
		})
	case len(parts) == 2 && parts[0] == "environments":
		if f.patchCode != 0 {
			w.WriteHeader(f.patchCode)
			return
		}
		var req apiclient.UpdateEnvironmentRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.protected[parts[1]] = req.Protected
		_ = enc.Encode(apiclient.EnvironmentResource{ID: parts[1], Protected: req.Protected})
	case path == "apps/git-sources":
		_, _ = w.Write([]byte(`[{"service_name":"web"},{"service_name":"api"},{"service_name":"ok"}]`))
	case strings.HasSuffix(path, "/apps"):
		_ = enc.Encode([]apiclient.AppResource{{Name: "web"}, {Name: "api"}, {Name: "ok"}})
	case strings.HasSuffix(path, "/webhook/register"):
		f.hooks[parts[1]] = f.registerState[parts[1]]
		f.source(w, parts[1])
	case f.broken != "" && path == "apps/"+f.broken+"/git-source":
		w.WriteHeader(http.StatusInternalServerError)
	case strings.HasSuffix(path, "/git-source"):
		f.source(w, parts[1])
	case strings.HasSuffix(path, "/webhook-deliveries"):
		_, _ = w.Write([]byte(`[]`))
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *psetFake) source(w http.ResponseWriter, app string) {
	_ = json.NewEncoder(w).Encode(map[string]any{"webhook_registration": map[string]string{"state": f.hooks[app], "error": "denied\x1b[31m"}})
}

func psetRun(t *testing.T, f *psetFake, want int, out any, args ...string) {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	var stdout, stderr bytes.Buffer
	args = append(append([]string{"projects"}, args...), "--json", "--api-url", srv.URL, "--token", "test-token")
	code := run("levelrail-cli", args, &stdout, &stderr, func(string) (string, bool) { return "", false })
	if code != want {
		t.Fatalf("exit %d, want %d\n%s%s", code, want, stdout.String(), stderr.String())
	}
	if err := json.Unmarshal(stdout.Bytes(), out); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, stdout.String())
	}
}

func psetFind(t *testing.T, items []psetItem, env, setting string) psetItem {
	t.Helper()
	i := slices.IndexFunc(items, func(it psetItem) bool { return it.Environment == env && it.Setting == setting })
	if i < 0 {
		t.Fatalf("no item %s %s in %+v", env, setting, items)
	}
	return items[i]
}

func TestProjectsCopySetupPlanAndProtection(t *testing.T) {
	f := newPsetFake()
	var res psetCopy
	psetRun(t, f, exitOK, &res, "copy-setup", "from", "to", "--dry-run")
	if len(f.writes) != 0 {
		t.Fatalf("dry run wrote %v", f.writes)
	}
	if it := psetFind(t, res.Items, "", "quota"); len(it.Raised) != 1 || !strings.HasPrefix(it.Raised[0], "max_apps 5 -> 10") || len(it.Notes) != 1 || !strings.Contains(it.Notes[0], "12 in use") {
		t.Errorf("quota = %+v, want only the app limit named as a raise, still below use", it)
	}

	psetRun(t, f, exitOK, &res, "copy-setup", "from", "to", "--yes")
	if it := psetFind(t, res.Items, "prod", "environment.protected"); it.Status != psetKept {
		t.Errorf("prod protection = %+v, want kept", it)
	}
	if !f.protected["to-prod"] || !f.protected["to-stage"] {
		t.Errorf("protected = %v, want both on", f.protected)
	}
	if slices.Contains(f.writes, "PATCH environments/to-prod") {
		t.Errorf("writes = %v, the protected environment must not be touched", f.writes)
	}
	if got, want := f.quotas["projects/to"], f.quotas["projects/from"]; got != want {
		t.Errorf("quota = %+v, want %+v", got, want)
	}
}

func TestProjectsCopySetupUnclearWriteIsNotResent(t *testing.T) {
	f := newPsetFake()
	f.putCode = http.StatusBadGateway
	var res psetCopy
	psetRun(t, f, exitAPIError, &res, "copy-setup", "from", "to", "--yes")
	if it := psetFind(t, res.Items, "", "quota"); it.Status != psetUnclear {
		t.Errorf("quota = %+v, want unclear", it)
	}
	puts := 0
	for _, w := range f.writes {
		if w == "PUT projects/to/quota" {
			puts++
		}
	}
	if puts != 1 {
		t.Errorf("quota writes = %d, want one for the scope: %v", puts, f.writes)
	}

	f = newPsetFake()
	f.putCode = http.StatusTooManyRequests
	psetRun(t, f, exitAPIError, &res, "copy-setup", "from", "to", "--yes")
	if it := psetFind(t, res.Items, "", "quota"); it.Status != psetRefused {
		t.Errorf("after 429 quota = %+v, want not tried", it)
	}
}

func TestProjectsSetupCheckAndWebhookRepair(t *testing.T) {
	f := newPsetFake()
	var check psetCheck
	// The fake serves no retention or policy routes, so the check is incomplete.
	psetRun(t, f, exitAPIError, &check, "setup-check", "to", "--like", "from")
	if check.Complete {
		t.Error("an incomplete check reports itself complete")
	}
	if !slices.ContainsFunc(check.Findings, func(fd psetFinding) bool { return fd.Code == "default_environment_unset" }) {
		t.Errorf("--like hides the own gaps: %+v", check.Findings)
	}
	codes := map[string]string{}
	for _, fd := range check.Findings {
		if fd.App != "" {
			codes[fd.App] = fd.Code
		}
	}
	if len(codes) != 2 || codes["web"] != psetHookMissing || codes["api"] != psetHookFailed {
		t.Errorf("webhook findings = %v", codes)
	}
	if len(f.writes) != 0 {
		t.Fatalf("setup-check wrote %v", f.writes)
	}

	var rep psetRepairResult
	psetRun(t, f, exitAPIError, &rep, "repair-webhooks", "to", "--yes")
	got := map[string]psetRepair{}
	for _, a := range rep.Apps {
		got[a.App] = a
	}
	if len(got) != 2 || got["web"].Status != psetRepaired || got["api"].Status != psetFailed {
		t.Errorf("repair = %+v", rep.Apps)
	}
	if strings.Contains(got["api"].Detail, "\x1b") {
		t.Errorf("detail keeps escape codes: %q", got["api"].Detail)
	}
	if len(f.writes) != 2 {
		t.Errorf("writes = %v, want one registration per app", f.writes)
	}
}

func TestProjectsCopySetupDefaultStaysProtected(t *testing.T) {
	f := newPsetFake()
	f.defaults = map[string]string{"from": "from-stage", "to": "to-prod"}
	f.patchCode = http.StatusConflict
	var res psetCopy
	psetRun(t, f, exitAPIError, &res, "copy-setup", "from", "to", "--yes")
	if it := psetFind(t, res.Items, "", psetSettingDef); it.Status != psetRefused {
		t.Errorf("default = %+v, want refused after the protect write failed", it)
	}
	if slices.Contains(f.writes, "PUT projects/to/default-environment") {
		t.Errorf("writes = %v", f.writes)
	}
}

func TestProjectsCopySetupHiddenDefaultAndUnsetLimit(t *testing.T) {
	f := newPsetFake()
	f.defaults = map[string]string{"from": "from-stage", "to": "hidden"}
	f.quotas["projects/from"] = apiclient.QuotaLimits{MaxMemoryMB: 4096}
	var res psetCopy
	psetRun(t, f, exitOK, &res, "copy-setup", "from", "to", "--dry-run")
	if slices.ContainsFunc(res.Items, func(it psetItem) bool { return it.Setting == psetSettingDef }) {
		t.Error("a default that cannot be read must not be replaced")
	}
	if it := psetFind(t, res.Items, "", "quota"); it.After != "max_apps instance default" || len(it.Raised) != 1 || it.Raised[0] != "max_apps 5 -> 20" {
		t.Errorf("quota = %+v, want the instance default named as a raise", it)
	}
}

func TestPsetKeptUnsureAndRetentionWarning(t *testing.T) {
	scan := psetScanItem(nil, "to", &psetScan{}, &psetScan{Set: true, Policy: psetWarn})
	if len(scan) != 1 || !scan[0].Unsure {
		t.Errorf("scan = %+v, want kept and unsure", scan)
	}
	ret := psetRetentionItem(nil, "to", &apiclient.ArtifactRetentionResource{Own: true, KeepRuns: 5}, &apiclient.ArtifactRetentionResource{KeepRuns: 20})
	if len(ret) != 1 || len(ret[0].Notes) != 1 {
		t.Errorf("retention = %+v, want a deletion warning", ret)
	}
	h := psetClassify("web", psetSource{Poll: &struct {
		Enabled       bool   `json:"enabled"`
		LastWebhookAt string `json:"last_webhook_at"`
	}{Enabled: true}, Registration: &struct {
		State             string `json:"state"`
		Error             string `json:"error"`
		MissingPermission string `json:"missing_permission"`
	}{State: psetStateMissing}})
	if h == nil || !strings.Contains(h.finding("levelrail-cli", "p").Why, "only by polling") {
		t.Errorf("hook = %+v, want the polling wording", h)
	}
}

func TestProjectsRepairWebhooksUnprovenAndUnread(t *testing.T) {
	f := newPsetFake()
	f.registerState = map[string]string{"web": "found", "api": "registered"}
	var rep psetRepairResult
	psetRun(t, f, exitAPIError, &rep, "repair-webhooks", "to", "--yes")
	if !slices.ContainsFunc(rep.Apps, func(a psetRepair) bool {
		return a.App == "web" && a.Status == psetUnproven && a.Detail == psetUnprovenDetail
	}) {
		t.Errorf("repair = %+v, want web reported as not proven", rep.Apps)
	}

	f = newPsetFake()
	f.broken = "ok"
	f.registerState = map[string]string{"web": "registered", "api": "registered"}
	psetRun(t, f, exitAPIError, &rep, "repair-webhooks", "to", "--yes")
	if len(rep.Notes) != 1 || len(rep.Apps) != 2 {
		t.Errorf("repair = %+v, want both repaired and one app noted as unread", rep)
	}
}

func TestPsetEnvironmentQuotaJudgedOnStoredLimits(t *testing.T) {
	// The parent caps both at 4 apps, which must not hide the environment's own change.
	from := &apiclient.QuotaResource{Effective: apiclient.QuotaLimits{MaxApps: 4}}
	to := &apiclient.QuotaResource{Limits: apiclient.QuotaLimits{MaxApps: 8}, Effective: apiclient.QuotaLimits{MaxApps: 4}}
	got := psetQuotaItems(nil, "environment", "e", "prod", "quota", from, to)
	if len(got) != 1 || !got[0].Raises {
		t.Errorf("items = %+v, want removing the environment's limit named as a raise", got)
	}
}
