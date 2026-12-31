package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRunBackupTargetsProbe(t *testing.T) {
	setTestHome(t, t.TempDir())
	var probe string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/backup-targets"):
			_, _ = w.Write([]byte(`[{"id":"x1","name":"offsite"}]`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/backup-targets/x1/probe"):
			_, _ = w.Write([]byte(probe))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	for _, tc := range []struct {
		probe, free string
		ok          bool
	}{
		{`{"ok":true,"latency_ms":12,"free_bytes":2048}`, "free: " + humanBytes(2048), true},
		{`{"ok":false,"latency_ms":12}`, "free: unknown", false},
	} {
		probe = tc.probe
		var out, errb bytes.Buffer
		code := run("levelrail-cli-test", []string{"backup-targets", "probe", "offsite", "--api-url", srv.URL, "--token", "t"}, &out, &errb, envMap())
		if (code == exitOK) != tc.ok || !strings.Contains(out.String(), tc.free) || !strings.Contains(out.String(), "latency: 12 ms") {
			t.Errorf("code = %d, stdout = %q, stderr = %q", code, out.String(), errb.String())
		}
	}
}
