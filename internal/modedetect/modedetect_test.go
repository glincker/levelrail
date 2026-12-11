package modedetect

import (
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

func TestDetect(t *testing.T) {
	for _, c := range []struct {
		name string
		f    Facts
		mode string
	}{
		{"managed vm wins", Facts{ManagedVM: true, K8sClusters: 1, PublicIPv4: true}, runtimesettings.ModeComputer},
		{"local mode", Facts{LocalMode: true}, runtimesettings.ModeComputer},
		{"kubernetes", Facts{K8sClusters: 1, GitSyncs: 1}, runtimesettings.ModeServer},
		{"git sync", Facts{GitSyncs: 2, PublicIPv4: true}, runtimesettings.ModeServer},
		{"many public", Facts{Agents: 2, PublicIPv4: true}, runtimesettings.ModeServer},
		{"many home", Facts{Agents: 1, HomeLAN: true}, runtimesettings.ModeHome},
		{"one public", Facts{PublicIPv4: true}, runtimesettings.ModeServer},
		{"one cloud behind nat", Facts{CloudHost: true}, runtimesettings.ModeServer},
		{"one home", Facts{HomeLAN: true}, runtimesettings.ModeHome},
		{"private only is unsure", Facts{}, ""},
		{"many private is unsure", Facts{Agents: 3}, ""},
	} {
		got := Detect(c.f)
		if got.Mode != c.mode || got.Reason == "" || (got.Mode == "") != (got.Confidence == Low) {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}

func TestNetworkAndFirmware(t *testing.T) {
	ifs := func(name string, addrs ...string) Interface {
		i := Interface{Name: name}
		for _, a := range addrs {
			i.Addrs = append(i.Addrs, netip.MustParseAddr(a))
		}
		return i
	}
	var f Facts
	f.Network([]Interface{ifs("eth0", "192.168.1.5", "2001:db8::1"), ifs("docker0", "172.17.0.1"), ifs("wg0", "10.0.0.1"), ifs("eth1", "100.100.1.1")})
	if f.PublicIPv4 || !f.HomeLAN {
		t.Fatalf("home: %+v", f)
	}
	f = Facts{}
	f.Network([]Interface{ifs("eth0", "10.1.0.4")})
	if f.PublicIPv4 || f.HomeLAN {
		t.Fatalf("vpc: %+v", f)
	}
	f.Network([]Interface{ifs("eth0", "203.0.113.9")})
	if !f.PublicIPv4 {
		t.Fatalf("public: %+v", f)
	}
	f = Facts{}
	f.Firmware(func(p string) ([]byte, error) {
		if strings.HasSuffix(p, "sys_vendor") {
			return []byte("Amazon EC2\n"), nil
		}
		return nil, errors.New("missing")
	})
	if !f.CloudHost {
		t.Fatal("cloud vendor not seen")
	}
}
