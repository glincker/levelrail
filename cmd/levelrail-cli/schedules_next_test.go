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

func TestSchedulesNextTruncates(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(apiclient.ScheduleOverview{Days: 1, Items: []apiclient.ScheduleEntry{
			{Kind: "backup", Targets: []string{"first"}}, {Kind: "backup", Targets: []string{"second"}},
		}})
	}))
	defer srv.Close()
	var stdout, stderr bytes.Buffer
	code := runSchedules("test", []string{"--next", "1", "--api-url", srv.URL, "--token", "t"}, &stdout, &stderr,
		func(string) (string, bool) { return "", false })
	if code != exitOK || !strings.Contains(stdout.String(), "first") || strings.Contains(stdout.String(), "second") {
		t.Fatalf("code = %d, stdout = %s, stderr = %s", code, stdout.String(), stderr.String())
	}
}
