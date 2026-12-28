package netguard

import (
	"errors"
	"net"
	"testing"
)

func TestControlRefusesOwnPublicAddress(t *testing.T) {
	old := interfaceAddrs
	t.Cleanup(func() { interfaceAddrs = old })
	interfaceAddrs = func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.ParseIP("93.184.216.34"), Mask: net.CIDRMask(24, 32)}}, nil
	}
	t.Setenv(AllowPrivateEnv, "")
	t.Setenv(publicHostEnv, "203.0.112.7")
	t.Setenv(AllowServerAddressEnv, "")
	check := controlAllowing(AllowPrivateEnv)
	for _, addr := range []string{"93.184.216.34:5432", "[::ffff:93.184.216.34]:80", "203.0.112.7:80"} {
		if err := check(addr); !errors.Is(err, ErrBlockedAddress) {
			t.Errorf("%s: err = %v, want ErrBlockedAddress", addr, err)
		}
	}
	if err := check("93.184.216.35:80"); err != nil {
		t.Errorf("neighbour refused: %v", err)
	}
	t.Setenv(AllowServerAddressEnv, "true")
	if err := check("93.184.216.34:80"); err != nil {
		t.Errorf("override ignored: %v", err)
	}
}
