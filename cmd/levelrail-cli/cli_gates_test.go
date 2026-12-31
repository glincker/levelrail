package main

import (
	"strings"
	"testing"
	"time"
)

func TestGateUnhealthy(t *testing.T) {
	failed := []statusAppRow{{State: "running"}, {State: "failed"}}
	if got := gateUnhealthy(exitOK, true, failed); got != exitCheckFailed {
		t.Errorf("failing app = %d, want %d", got, exitCheckFailed)
	}
	if got := gateUnhealthy(exitOK, false, failed); got != exitOK {
		t.Errorf("without the flag = %d, want %d", got, exitOK)
	}
	if got := gateUnhealthy(exitOK, true, failed[:1]); got != exitOK {
		t.Errorf("all running = %d, want %d", got, exitOK)
	}
}

func TestDomainsCertificatesExpiryGate(t *testing.T) {
	srv := newListEchoServer(t, nil, []certificateResource{{Domain: "example.com", NotAfter: time.Now().Add(72 * time.Hour)}})
	defer srv.Close()

	for _, tc := range []struct {
		window string
		want   int
	}{{"14d", exitCheckFailed}, {"1h", exitOK}} {
		var stdout, stderr strings.Builder
		got := runDomainsCertificates("cli", []string{"--api-url", srv.URL, "--fail-expiring-within", tc.window}, &stdout, &stderr, func(string) (string, bool) { return "", false })
		if got != tc.want {
			t.Errorf("window %s: exit = %d, want %d (%s)", tc.window, got, tc.want, stderr.String())
		}
	}
}
