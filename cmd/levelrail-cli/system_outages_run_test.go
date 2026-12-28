package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRunMissedJobsPreviewRunsNothing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("preview sent %s %s", r.Method, r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"missed_tasks":[{"id":"t1","app":"web"}],"missed_backups":[{"database":"db"}]}`))
	}))
	defer srv.Close()
	out, err := runMissedJobs(context.Background(), apiclient.NewClient(srv.URL, "t"), "o1", false)
	if err != nil || len(out.Jobs) != 2 || out.Jobs[0].Result != "would run" {
		t.Fatalf("out %+v, err %v", out, err)
	}
}
