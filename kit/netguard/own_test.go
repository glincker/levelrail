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
	for _, addr := range []string{"93.184.216.34:5432", "[::ffff:93.184.216.34]:8080", "203.0.112.7:6379"} {
		if err := check(addr); !errors.Is(err, ErrBlockedAddress) {
			t.Errorf("%s: err = %v, want ErrBlockedAddress", addr, err)
		}
	}
	if err := check("93.184.216.35:80"); err != nil {
		t.Errorf("neighbour refused: %v", err)
	}
	t.Setenv(AllowServerAddressEnv, "true")
	if err := check("93.184.216.34:5432"); err != nil {
		t.Errorf("override ignored: %v", err)
	}
}

func TestOwnAddressAllowsOnlyIngressPorts(t *testing.T) {
	old := interfaceAddrs
	t.Cleanup(func() { interfaceAddrs = old })
	interfaceAddrs = func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.ParseIP("93.184.216.34"), Mask: net.CIDRMask(24, 32)}}, nil
	}
	t.Setenv(AllowPrivateEnv, "")
	t.Setenv(publicHostEnv, "")
	t.Setenv(AllowServerAddressEnv, "")
	t.Setenv("APP_INGRESS_HTTP_ADDR", "")
	t.Setenv("APP_INGRESS_HTTPS_ADDR", ":8443")
	for name, check := range map[string]func(string) error{
		"default":          controlAllowing(AllowPrivateEnv),
		"private networks": policyControl(IsPrivateNetworkAllowed),
	} {
		for _, addr := range []string{"93.184.216.34:80", "93.184.216.34:443", "93.184.216.34:8443"} {
			if err := check(addr); err != nil {
				t.Errorf("%s %s: %v", name, addr, err)
			}
		}
		if err := check("93.184.216.34:5432"); !errors.Is(err, ErrBlockedAddress) {
			t.Errorf("%s 5432: err = %v, want ErrBlockedAddress", name, err)
		}
	}
}
