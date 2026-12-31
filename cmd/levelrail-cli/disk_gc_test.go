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

func TestRun_DiskGCNextCommandAndExit(t *testing.T) {
	cases := []struct {
		name string
		rep  apiclient.DiskGCReport
		code int
		hint bool
	}{
		{"preview", apiclient.DiskGCReport{DryRun: true, TotalReclaimBytes: 1024}, exitOK, true},
		{"nothing to remove", apiclient.DiskGCReport{DryRun: true}, exitOK, false},
		{"category failed", apiclient.DiskGCReport{Categories: []apiclient.DiskGCCategory{{Category: "images", Error: "boom"}}}, exitAPIError, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(tc.rep)
			}))
			defer srv.Close()
			var out, errOut bytes.Buffer
			code := run("levelrail-cli-test", []string{"disk", "gc", "--api-url", srv.URL}, &out, &errOut, envMap())
			if code != tc.code {
				t.Errorf("exit = %d, want %d (%s)", code, tc.code, errOut.String())
			}
			if got := strings.Contains(out.String(), "disk gc --apply"); got != tc.hint {
				t.Errorf("hint = %v, want %v: %s", got, tc.hint, out.String())
			}
		})
	}
}
