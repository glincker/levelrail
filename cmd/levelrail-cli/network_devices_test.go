package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_NetworkDevicesListShowsCertificate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"devices":[{"id":"nd_1","name":"gw","cert_expires_at":"2027-01-02T00:00:00Z","cert_status":"expiring_soon"}]}`))
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"network-devices", "list", "--api-url", srv.URL})

	if !strings.Contains(stdout, "2027-01-02 (expiring soon)") {
		t.Errorf("stdout = %q, want the certificate end date and status", stdout)
	}
}
