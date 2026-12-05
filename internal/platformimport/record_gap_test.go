package platformimport

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestRecordGapReport(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/apps" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte(`[{"id":"a","name":7,"new_status":"x","region":{"name":"eu"}}]`))
	}))
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	if _, err := Record(context.Background(), Heroku, srv.URL, recordToken, dir, recordOpts()); err == nil {
		t.Log("discovery tolerated the failures")
	}
	rep, err := Gaps(dir)
	if err != nil {
		t.Fatal(err)
	}
	text := rep.Text()
	for _, want := range []string{"unexpected type  $[].name: got number, importer expects string", "missing          $[].stack", "ignored          $[].new_status (string)"} {
		if !strings.Contains(text, want) {
			t.Errorf("report lacks %q:\n%s", want, text)
		}
	}
	if slices.Contains(rep.NotRecorded, "/apps") {
		t.Errorf("not recorded = %v", rep.NotRecorded)
	}
}

func TestRecordGapReportFailedRoute(t *testing.T) {
	dir := t.TempDir()
	if _, err := Record(context.Background(), Coolify, recordServer(t).URL, recordToken, dir, recordOpts()); err != nil {
		t.Fatal(err)
	}
	rep, err := Gaps(dir)
	if err != nil {
		t.Fatal(err)
	}
	if text := rep.Text(); !strings.Contains(text, "HTTP [404]") {
		t.Errorf("report lacks the failed route:\n%s", text)
	}
}
