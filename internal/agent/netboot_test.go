package agent

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/agent/agentpb"
)

func TestReadNetBoot(t *testing.T) {
	now := time.Unix(1800000000, 0)
	files := map[string]string{"/proc/stat": "cpu 1\nbtime 1700000000\n"}
	read := func(n string) ([]byte, error) {
		if v, ok := files[n]; ok {
			return []byte(v), nil
		}
		return nil, os.ErrNotExist
	}
	eth := hostInterface{name: "eth0", addrs: []string{"10.0.0.2", "fe80::1", "junk"}}
	ifs := []hostInterface{eth, {name: "veth12", addrs: []string{"10.9.0.1"}}, {name: "docker0", addrs: []string{"172.17.0.1"}}}
	list := func() ([]hostInterface, error) { return ifs, nil }

	got := readNetBoot(read, "linux", list, now)
	if got == nil || got.BootUnixSeconds != 1700000000 || len(got.Interfaces) != 1 || strings.Join(got.Interfaces[0].Addresses, ",") != "10.0.0.2" {
		t.Fatalf("got %+v", got)
	}
	files["/.dockerenv"] = ""
	ifs = []hostInterface{eth}
	if boxed := readNetBoot(read, "linux", list, now); boxed == nil || boxed.Interfaces != nil || boxed.BootUnixSeconds == 0 {
		t.Errorf("own network namespace must report no addresses: %+v", boxed)
	}
}

func TestNetBootFromPBUnknownAndBounded(t *testing.T) {
	if got := netBootFromPB(&agentpb.OnboardingReport{}); got != nil {
		t.Errorf("old agent: %+v", got)
	}
	in := &agentpb.OnboardingReport{BootUnixSeconds: -5}
	for range 100 {
		in.Interfaces = append(in.Interfaces, &agentpb.NetworkInterface{Name: "e\x1b" + strings.Repeat("x", 500), Addresses: []string{"10.0.0.1"}})
	}
	got := netBootFromPB(in)
	if got == nil || got.BootUnixSeconds != 0 || len(got.Interfaces) != 32 || len(got.Interfaces[0].Name) > 128 || strings.Contains(got.Interfaces[0].Name, "\x1b") {
		t.Errorf("got %+v", got)
	}
}
