package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDatabaseInsightCommands(t *testing.T) {
	for _, c := range []cliReadCase{
		{"backup-days", []string{"databases", "backup-days", "shop"}, "/api/v1/databases/shop/backup-days",
			`{"database":"shop","days":[{"date":"2026-03-04","succeeded":2,"failed":1}]}`,
			[]string{"SUCCEEDED", "2026-03-04"}},
		{"restore-estimate", []string{"databases", "restore-estimate", "shop"}, "/api/v1/databases/shop/restore-estimate",
			`{"database":"shop","known":true,"median_seconds":90,"samples":4}`,
			[]string{"median 1m30s from 4 past restores"}},
		{"restore-estimate unknown", []string{"databases", "restore-estimate", "shop"}, "/api/v1/databases/shop/restore-estimate",
			`{"database":"shop","known":false}`,
			[]string{"unknown: no past successful restore"}},
	} {
		t.Run(c.name, func(t *testing.T) { checkReadCommand(t, c) })
	}
}

func TestDatabaseReportAndSchemaExportWriteFile(t *testing.T) {
	const doc = "# shop document\n"
	exportURL, _ := routeStub(t, map[string]stubReply{"GET /api/v1/databases/shop/schema/export": {body: doc}})
	// The report command reads JSON and markdown from one path, told apart by the query.
	reportSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("format") == "markdown" {
			_, _ = io.WriteString(w, doc)
			return
		}
		_, _ = io.WriteString(w, `{"database":"shop"}`)
	}))
	t.Cleanup(reportSrv.Close)
	for name, apiURL := range map[string]string{"report": reportSrv.URL, "schema-export": exportURL} {
		t.Run(name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "out.md")
			code, out, errOut := runCLI("databases", name, "shop", "--file", file, "--api-url", apiURL)
			if code != exitOK || !strings.Contains(out, "wrote "+file) {
				t.Fatalf("exit %d out %q stderr %q", code, out, errOut)
			}
			got, err := os.ReadFile(file) //nolint:gosec // test temp file
			if err != nil || string(got) != doc {
				t.Errorf("file = %q, err %v", got, err)
			}
			if code, out, _ = runCLI("databases", name, "shop", "--api-url", apiURL); code != exitOK || !strings.Contains(out, doc) {
				t.Errorf("stdout exit %d out %q", code, out)
			}
		})
	}
}

func TestDatabaseInsightCommandsFail(t *testing.T) {
	url, _ := routeStub(t, nil)
	for _, name := range []string{"backup-days", "report", "schema-export", "restore-estimate"} {
		if code, _, _ := runCLI("databases", name, "--api-url", url); code == exitOK {
			t.Errorf("%s without a name exited 0", name)
		}
		if code, _, _ := runCLI("databases", name, "ghost", "--api-url", url); code == exitOK {
			t.Errorf("%s of an unknown database exited 0", name)
		}
	}
}
