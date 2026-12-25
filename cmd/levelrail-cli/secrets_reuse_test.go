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

func runReuseCLI(t *testing.T, h http.HandlerFunc, args ...string) (int, string) {
	t.Helper()
	// A saved login on the machine must never reach the test server.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	var out, errb bytes.Buffer
	code := run("levelrail-cli", append(append([]string{"secrets", "reuse"}, args...), "--api-url", srv.URL, "--token", "t"), &out, &errb, envMap())
	return code, out.String() + errb.String()
}

func TestSecretsReuse_ListsTheFix(t *testing.T) {
	list := apiclient.SecretReuseList{MinLength: 12, Groups: []apiclient.SecretReuseGroup{{
		ID: "reuse_1", Project: "shop", Keys: []string{"STRIPE_KEY"}, AppCount: 2,
		Places: []apiclient.SecretReusePlace{{Kind: "project", ID: "p1", Key: "STRIPE_KEY"}},
	}}}
	calls := 0
	code, out := runReuseCLI(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		var req apiclient.SecretReuseFindRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Project != "shop" || req.StepUp != nil {
			t.Errorf("request = %+v, %v", req, err)
		}
		writeJSONResp(w, http.StatusOK, list)
	}, "--project", "shop")
	if code != exitOK || calls != 1 || !strings.Contains(out, "secrets reuse share reuse_1 --to project:p1") {
		t.Fatalf("exit %d after %d calls\n%s", code, calls, out)
	}
}

func TestSecretsReuseShare_StopsBeforeNewApps(t *testing.T) {
	place := apiclient.SecretReusePlace{Kind: "project", ID: "p1", Name: "shop", Key: "STRIPE_KEY", NewApps: []string{"worker"},
		Rows: []apiclient.SecretReuseRow{{App: "web", Key: "STRIPE_KEY", Status: "planned"}, {App: "api", Key: "STRIPE_KEY", Status: "planned"}}}
	var applied []apiclient.SecretReuseShareRequest
	h := func(w http.ResponseWriter, r *http.Request) {
		var req apiclient.SecretReuseShareRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.DryRun == nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		res := apiclient.SecretReuseShareResult{DryRun: *req.DryRun, PlanHash: "h1", Place: place}
		if !*req.DryRun {
			applied = append(applied, req)
			res.Place.Exists = true
			res.Place.Rows = []apiclient.SecretReuseRow{{App: "web", Key: "STRIPE_KEY", Status: "moved"}, {App: "api", Key: "STRIPE_KEY", Status: "kept", Reason: "changed"}}
		}
		writeJSONResp(w, http.StatusOK, res)
	}
	code, out := runReuseCLI(t, h, "share", "reuse_1", "--to", "project:p1", "--yes")
	if code != exitCheckFailed || len(applied) != 0 || !strings.Contains(out, "Would newly receive it: worker") {
		t.Fatalf("exit %d, applied %d\n%s", code, len(applied), out)
	}
	code, out = runReuseCLI(t, h, "share", "reuse_1", "--to", "project:p1", "--yes", "--allow-new-apps")
	if code != exitCheckFailed || len(applied) != 1 || applied[0].PlanHash != "h1" || !strings.Contains(out, "it changed during the run") {
		t.Fatalf("a kept copy must fail the command: exit %d, applied %+v\n%s", code, applied, out)
	}
	if code, _ = runReuseCLI(t, h, "share", "reuse_1", "--to", "shop", "--yes"); code == exitOK || len(applied) != 1 {
		t.Errorf("a bad target = exit %d, applied %d", code, len(applied))
	}
}

func TestSecretsReuse_RefusedTokenNamesTheWayOut(t *testing.T) {
	for _, tc := range []struct {
		code string
		want []string
	}{
		{"token_reveal_ability", []string{"secrets:reveal ability", "write:sensitive and secrets:reveal", "--token", "APP_SECRET_REVEAL_TOKENS=on"}},
		{"token_reveal_disabled", []string{"APP_SECRET_REVEAL_TOKENS is off", "set APP_SECRET_REVEAL_TOKENS=on"}},
	} {
		for _, args := range [][]string{nil, {"share", "reuse_1", "--to", "project:p1"}, {"replace", "reuse_1"}, {"--json"}} {
			calls := 0
			code, out := runReuseCLI(t, func(w http.ResponseWriter, _ *http.Request) {
				calls++
				writeJSONResp(w, http.StatusForbidden, map[string]string{"error": "refused", "code": tc.code})
			}, args...)
			if code == exitOK || calls != 1 || strings.Contains(out, "whoami") {
				t.Errorf("%s %v: exit %d after %d calls\n%s", tc.code, args, code, calls, out)
			}
			for _, want := range append(tc.want, "Used more than once") {
				if !strings.Contains(out, want) {
					t.Errorf("%s %v misses %q\n%s", tc.code, args, want, out)
				}
			}
		}
	}
	if help := secretsReuseUsage("levelrail-cli"); !strings.Contains(help, "APP_SECRET_REVEAL_TOKENS=on") || !strings.Contains(help, "secrets:reveal") {
		t.Error("the help does not say what a token needs")
	}
}

func TestDescribePendingChanges_NamesSharedKeys(t *testing.T) {
	got := describePendingChanges(apiclient.PendingChanges{Changes: []apiclient.PendingChange{
		{Kind: "env", Keys: []string{"LOG_LEVEL"}}, {Kind: "shared", Keys: []string{"STRIPE_KEY"}},
	}})
	if got != "env LOG_LEVEL; shared STRIPE_KEY" {
		t.Errorf("pending = %q", got)
	}
}
