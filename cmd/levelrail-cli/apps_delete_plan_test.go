package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newRemovalServer(t *testing.T, requests *[]string, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/v1/apps/web") {
			*requests = append(*requests, r.Method+" "+r.URL.RequestURI())
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(body))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRun_AppsDelete_Plan(t *testing.T) {
	var requests []string
	srv := newRemovalServer(t, &requests, `{"app":"web","groups":[
		{"kind":"webhook","allowed":true,"items":[{"name":"https://x.example.com/hook","removable":false,"reason":"added_by_hand","message":"it was added by hand"}]},
		{"kind":"alerts","allowed":true,"items":[{"id":"r1","name":"cpu\u001b[2J","removable":true}]}],
		"used_by":[{"app":"shop","kind":"start_order"}],"used_by_hidden":2,"note":"n"}`)
	stdout, _ := runCLIExpectOK(t, []string{"apps", "delete", "web", "--plan", "--api-url", srv.URL})
	if len(requests) != 1 || requests[0] != "GET /api/v1/apps/web/removal-plan" {
		t.Fatalf("requests = %v, want only the plan", requests)
	}
	for _, want := range []string{"stays: it was added by hand", "shop: start order", "2 more app(s)", "--cleanup alerts\n"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout lacks %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "\x1b") {
		t.Errorf("stdout carries a control character from the server: %q", stdout)
	}
}

func TestRun_DeployApprovals_DeleteCleanup(t *testing.T) {
	const approval = `{"id":"a1","service_name":"web","action":"delete_app","status":"approved","requested_by_name":"Sam","held_path":"/api/v1/apps/web?cleanup=webhook","also_removes":["webhook","dns"]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			_, _ = w.Write([]byte(`{"approval":` + approval + `,"cleanup":[{"app":"web","kind":"dns","name":"web.example.com","state":"unclear","message":"check it"}]}`))
			return
		}
		_, _ = w.Write([]byte(approval))
	}))
	defer srv.Close()
	stdout, _ := runCLIExpectOK(t, []string{"deploy-approvals", "get", "a1", "--api-url", srv.URL})
	if !strings.Contains(stdout, "repository webhook, DNS record (data volumes are kept)") {
		t.Errorf("get hides the cleanup:\n%s", stdout)
	}
	var out, errOut strings.Builder
	code := run("levelrail-cli-test", []string{"deploy-approvals", "approve", "a1", "--api-url", srv.URL}, &out, &errOut, envMap())
	if code != exitPartial || !strings.Contains(out.String(), "NOT CONFIRMED") {
		t.Errorf("approve = %d %s %s, want %d and the unclear record", code, out.String(), errOut.String(), exitPartial)
	}
}

func TestRun_DeployApprovals_DeleteSaysWhatIsLeft(t *testing.T) {
	const approval = `{"id":"a1","service_name":"web","action":"delete_app","status":"approved"}`
	for name, tc := range map[string]struct {
		extra    string
		want     string
		wantCode int
	}{
		"data kept":        {`,"volumes_kept":[{"name":"data","node_name":"node-b","reason":"node offline"}]`, "data NOT removed: volume data on node-b (node offline)", exitPartial},
		"teardown pending": {`,"teardown_pending":true`, "containers are not removed yet", exitOK},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"approval":` + approval + tc.extra + `}`))
		}))
		var out, errOut strings.Builder
		code := run("levelrail-cli-test", []string{"deploy-approvals", "approve", "a1", "--api-url", srv.URL}, &out, &errOut, envMap())
		srv.Close()
		if code != tc.wantCode || !strings.Contains(out.String(), tc.want) {
			t.Errorf("%s: approve = %d %q %q, want %d and %q", name, code, out.String(), errOut.String(), tc.wantCode, tc.want)
		}
	}
}

func TestRun_AppsDelete_Cleanup(t *testing.T) {
	const removed = `{"status":"deleted","cleanup":[{"app":"web","kind":"alerts","id":"r1","name":"cpu","state":"removed"}]}`
	const unclear = `{"status":"deleted","cleanup":[{"app":"web","kind":"webhook","name":"https://x.example.com/hook","state":"unclear","message":"check it"}]}`
	tests := []struct {
		name     string
		cleanup  string
		body     string
		wantReq  string
		wantCode int
	}{
		{"all maps dns to its own option", "all", removed, "DELETE /api/v1/apps/web?cleanup=webhook%2Calerts%2Cstatus%2Cmonitors&remove_dns=true", exitOK},
		{"unconfirmed webhook", "webhook", unclear, "DELETE /api/v1/apps/web?cleanup=webhook", exitPartial},
		{"unknown kind sends nothing", "webhook,volumes", removed, "", exitValidation},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var requests []string
			srv := newRemovalServer(t, &requests, tc.body)
			var stdout, stderr strings.Builder
			code := run("levelrail-cli-test", []string{"apps", "delete", "web", "--yes", "--json", "--cleanup", tc.cleanup, "--api-url", srv.URL}, &stdout, &stderr, envMap())
			if code != tc.wantCode {
				t.Errorf("exit = %d, want %d (%s %s)", code, tc.wantCode, stdout.String(), stderr.String())
			}
			if got := strings.Join(requests, " "); got != tc.wantReq {
				t.Errorf("requests = %q, want %q", got, tc.wantReq)
			}
			if !json.Valid([]byte(stdout.String())) {
				t.Errorf("stdout is not one JSON document: %s", stdout.String())
			}
		})
	}
}
