package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBackupsDrillAllReportsFailureAndRPO(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/apps":
			_, _ = w.Write([]byte(`[{"name":"web"}]`))
		case strings.HasSuffix(r.URL.Path, "/restore-proof"):
			_, _ = w.Write([]byte(`{"app":"web","state":"never","total":1,"rpo_seconds":7200,"resources":[{"kind":"volume","name":"data","state":"never"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	var out, errb bytes.Buffer
	code := run("levelrail-cli-test", []string{"backups", "drill", "--all", "--api-url", srv.URL}, &out, &errb, envMap())
	if code == 0 || !strings.Contains(out.String(), "no succeeded backup to drill") || !strings.Contains(out.String(), "2h0m0s old (RPO)") {
		t.Fatalf("code %d out %q err %q", code, out.String(), errb.String())
	}
}

func TestBackupsDrillAllFailsWhenNothingWasDrilledOrProofUnreadable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/apps" {
			_, _ = w.Write([]byte(`[{"name":"web"}]`))
			return
		}
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()
	var out, errb bytes.Buffer
	code := run("levelrail-cli-test", []string{"backups", "drill", "--all", "--api-url", srv.URL}, &out, &errb, envMap())
	if code == 0 || !strings.Contains(errb.String(), "could not read the restore proof") {
		t.Fatalf("code %d out %q err %q", code, out.String(), errb.String())
	}
}
