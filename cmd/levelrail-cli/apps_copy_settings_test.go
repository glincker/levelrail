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

func newAppCopyServer(t *testing.T, applied string) (*[]apiclient.AppSettingsCopyRequest, string) {
	t.Helper()
	var got []apiclient.AppSettingsCopyRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req apiclient.AppSettingsCopyRequest
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/apps/web/settings/copy" || json.NewDecoder(r.Body).Decode(&req) != nil {
			http.NotFound(w, r)
			return
		}
		got = append(got, req)
		status := applied
		if req.DryRun {
			status = "would_copy"
		}
		writeJSONResp(w, http.StatusMultiStatus, apiclient.AppSettingsCopyResponse{
			From: "web", DryRun: req.DryRun, Counts: map[string]int{status: 1, "same": 1},
			Results: []apiclient.AppSettingsCopyRow{
				{App: "api", Section: "rollout", Status: status, After: "max_surge=1"},
				{App: "shop", Section: "rollout", Status: "same", Before: "max_surge=1", After: "max_surge=1"},
			},
		})
	}))
	t.Cleanup(srv.Close)
	return &got, srv.URL
}

func runAppCopy(url string, args ...string) (int, string) {
	var out, errb bytes.Buffer
	full := append([]string{"apps", "copy-settings"}, args...)
	code := run("levelrail-cli", append(full, "--api-url", url, "--token", "t"), &out, &errb, envMap())
	return code, out.String()
}

func TestAppsCopySettings_PreviewThenApply(t *testing.T) {
	got, url := newAppCopyServer(t, "copied")
	code, out := runAppCopy(url, "web", "--to", "api, shop")
	if code != exitOK || len(*got) != 1 || !(*got)[0].DryRun || !strings.Contains(out, "Preview: 1 setting(s)") {
		t.Fatalf("preview = %d %+v\n%s", code, *got, out)
	}
	code, out = runAppCopy(url, "web", "--to", "api,shop", "--yes", "--json")
	if code != exitOK || len(*got) != 3 {
		t.Fatalf("apply = %d with %d requests\n%s", code, len(*got), out)
	}
	last := (*got)[2]
	if last.DryRun || len(last.Expected) != 1 || last.Expected[0].App != "api" || last.Expected[0].After != "max_surge=1" {
		t.Errorf("apply request = %+v, want the previewed row only", last)
	}
	var doc apiclient.AppSettingsCopyResponse
	if err := json.Unmarshal([]byte(out), &doc); err != nil || doc.DryRun {
		t.Errorf("stdout is not one result document: %v\n%s", err, out)
	}
}

func TestAppsCopySettings_ExitCodes(t *testing.T) {
	for status, want := range map[string]int{"changed": exitCheckFailed, "failed": exitAPIError} {
		_, url := newAppCopyServer(t, status)
		if code, out := runAppCopy(url, "web", "--tag", "tier:edge", "--yes"); code != want {
			t.Errorf("%s exit = %d, want %d\n%s", status, code, want, out)
		}
	}
	got, url := newAppCopyServer(t, "copied")
	for _, args := range [][]string{
		{"web"}, {"web", "--to", "api", "--tag", "x"}, {"web", "--to", "api", "--only", "domains"}, {"web", "--to", "api", "--spread", "30"},
	} {
		if code, _ := runAppCopy(url, args...); code != exitValidation {
			t.Errorf("%v exit = %d, want %d", args, code, exitValidation)
		}
	}
	if len(*got) != 0 {
		t.Errorf("invalid input reached the server: %+v", *got)
	}
}
