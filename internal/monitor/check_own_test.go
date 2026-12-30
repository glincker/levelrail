package monitor

import (
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/kit/netguard"
)

func TestGuardControlOwnAddressPorts(t *testing.T) {
	t.Setenv(netguard.AllowPrivateEnv, "")
	t.Setenv(netguard.AllowServerAddressEnv, "")
	t.Setenv("APP_PUBLIC_HOST", "93.184.216.34")
	if err := guardControl("tcp", "93.184.216.34:443", nil); err != nil {
		t.Errorf("443: %v", err)
	}
	if err := guardControl("tcp", "93.184.216.34:5432", nil); !errors.Is(err, netguard.ErrBlockedAddress) {
		t.Errorf("5432: err = %v, want ErrBlockedAddress", err)
	}
}

func TestPingTargetRefusesOwnAddress(t *testing.T) {
	c := NewChecker(testConfig())
	t.Setenv(netguard.AllowServerAddressEnv, "")
	t.Setenv("APP_PUBLIC_HOST", "93.184.216.34")
	for _, tt := range []struct{ host, private, reason string }{
		{"93.184.216.34", "", ReasonBlocked},
		{"93.184.216.35", "", ""},
		{"93.184.216.34", "true", ""},
	} {
		t.Setenv(netguard.AllowPrivateEnv, tt.private)
		if _, reason := c.pingTarget(context.Background(), tt.host); reason != tt.reason {
			t.Errorf("%s private=%q: reason = %q, want %q", tt.host, tt.private, reason, tt.reason)
		}
	}
}
