package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestGapVerbsCallTheirRoutes(t *testing.T) {
	crontab := filepath.Join(t.TempDir(), "crontab")
	if err := os.WriteFile(crontab, []byte("0 3 * * * backup\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.Path)
		_, _ = w.Write([]byte(`{"report":{"complete":true},"plan":{}}`))
	}))
	defer srv.Close()

	for _, tc := range []struct {
		args []string
		want []string
	}{
		{[]string{"jobs", "preview-crontab", "web", "--file", crontab}, []string{"POST /api/v1/apps/web/jobs/import-preview"}},
		{[]string{"apps", "metrics", "web", "--scraped", "--scrape-detect"}, []string{"POST /api/v1/apps/web/scrape-target/detect"}},
		{[]string{"storage", "buckets", "copy", "--from", "a", "--to", "b", "--server-side", "--dry-run"}, []string{"POST /api/v1/storage/buckets/a/copy"}},
		{[]string{"storage", "buckets", "copy", "--from", "a", "--to", "b", "--server-side", "--yes"}, []string{"POST /api/v1/storage/buckets/a/copy", "POST /api/v1/storage/buckets/a/copy"}},
		{[]string{"flags", "evaluate", "new-ui", "--attr", "plan=pro"}, []string{"POST /ofrep/v1/evaluate/flags/new-ui"}},
		{[]string{"flags", "evaluate"}, []string{"POST /ofrep/v1/evaluate/flags"}},
		{[]string{"device-configs", "download", "d1", "v1"}, []string{"GET /api/v1/device-configs/d1/versions/v1"}},
	} {
		got = nil
		runCLIExpectOK(t, append(tc.args, "--api-url", srv.URL, "--token", "t"))
		if !slices.Equal(got, tc.want) {
			t.Errorf("%v called %v, want %v", tc.args, got, tc.want)
		}
	}
}
