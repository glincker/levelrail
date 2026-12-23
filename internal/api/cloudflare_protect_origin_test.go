package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/cloudflarehub"
)

func TestProtectOrigin(t *testing.T) {
	for addr, want := range map[string]string{
		":8080":             "http://host.docker.internal:8080",
		"0.0.0.0:8080":      "http://host.docker.internal:8080",
		"127.0.0.1:8080":    "http://host.docker.internal:8080",
		"192.168.1.20:8080": "http://192.168.1.20:8080",
		"[fd00::20]:8080":   "http://[fd00::20]:8080",
	} {
		rt := &Router{dashboardListenAddr: addr}
		if got := rt.protectOrigin(cloudflarehub.ProtectTargetDashboard); got != want {
			t.Errorf("protectOrigin with %q = %q, want %q", addr, got, want)
		}
	}
}
