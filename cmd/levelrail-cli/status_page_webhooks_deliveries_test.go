package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStatusWebhookDeliveries(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/status-page/webhooks/wh1/deliveries" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, `[{"id":"d1","event_type":"incident.created","state":"failed","attempts":3,"status_code":500,"last_error":"receiver error","created_at":"2026-12-28T10:00:00Z"}]`)
	}))
	defer srv.Close()
	var stdout, stderr bytes.Buffer
	if code := run("levelrail-cli-test", []string{"status-page", "webhooks", "deliveries", "wh1", "--api-url", srv.URL}, &stdout, &stderr, envMap()); code != exitOK {
		t.Fatalf("code %d, stderr %s", code, stderr.String())
	}
	for _, want := range []string{"incident.created", "receiver error", "webhooks resend wh1 --failed"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("output lacks %q: %s", want, stdout.String())
		}
	}
}
