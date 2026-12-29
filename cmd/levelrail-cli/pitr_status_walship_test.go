package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestPrintWALShip(t *testing.T) {
	tests := []struct {
		name string
		ship *apiclient.WALShipResource
		want string
	}{
		{"none yet", nil, "not shipped yet"},
		{"healthy", &apiclient.WALShipResource{LastSuccessAt: "2026-10-05T00:00:00Z", Shipped: 4}, "last shipped 2026-10-05T00:00:00Z (4 segments"},
		{"failing", &apiclient.WALShipResource{LastAttemptAt: "t1", LastError: "bucket down"}, "FAILING since t1: bucket down"},
	}
	for _, tt := range tests {
		var buf bytes.Buffer
		printWALShip(&buf, tt.ship)
		if !strings.Contains(buf.String(), tt.want) {
			t.Errorf("%s: output %q missing %q", tt.name, buf.String(), tt.want)
		}
	}
}

func TestPITRStatusRestoreUnavailable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"enabled":true,"restore_modes":[],"has_base_backup":true,"window_start":"a","window_end":"b"}`))
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	code := runPITRStatus("levelrail", []string{"--api-url", srv.URL, "--token", "t", "main"}, &stdout, &stderr, func(string) (string, bool) { return "", false })
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	if out := stdout.String(); !strings.Contains(out, "restore unavailable") || strings.Contains(out, "recoverable window") {
		t.Errorf("output = %q", out)
	}
}
