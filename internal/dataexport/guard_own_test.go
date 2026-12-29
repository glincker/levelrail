package dataexport

import (
	"errors"
	"testing"

	"github.com/glincker/levelrail/kit/netguard"
)

func TestGuardedDialerOwnAddressPorts(t *testing.T) {
	t.Setenv(AllowPrivateEnv, "")
	t.Setenv(netguard.AllowPrivateEnv, "")
	t.Setenv(netguard.AllowServerAddressEnv, "")
	t.Setenv("APP_PUBLIC_HOST", "93.184.216.34")
	control := guardedDialer().Control
	if err := control("tcp", "93.184.216.34:443", nil); err != nil {
		t.Errorf("443: %v", err)
	}
	if err := control("tcp", "93.184.216.34:5432", nil); !errors.Is(err, ErrBlockedDestination) {
		t.Errorf("5432: err = %v, want ErrBlockedDestination", err)
	}
}
