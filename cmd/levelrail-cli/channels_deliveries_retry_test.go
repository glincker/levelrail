package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestChannelsDeliveriesRetry(t *testing.T) {
	var hit string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit = r.Method + " " + r.URL.Path
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	var stdout, stderr bytes.Buffer
	if code := run("levelrail-cli-test", []string{"channels", "deliveries", "retry", "ch1", "d1", "--api-url", srv.URL}, &stdout, &stderr, envMap()); code != exitOK {
		t.Fatalf("code %d, stderr %s", code, stderr.String())
	}
	if want := "POST /api/v1/notification-channels/ch1/deliveries/d1/retry"; hit != want {
		t.Errorf("hit %q, want %q", hit, want)
	}
	if !strings.Contains(stdout.String(), "d1 sent again") {
		t.Errorf("stdout = %s", stdout.String())
	}
}
