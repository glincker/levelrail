package monitor

import (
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
