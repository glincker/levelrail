package netscan

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"
	"time"
)

func TestRangesRefusesPublicForeignAndWide(t *testing.T) {
	local := []LocalNetwork{{Interface: "eth0", Address: netip.MustParsePrefix("192.168.1.20/16")}}
	got, err := Ranges(local, "")
	if err != nil || len(got) != 1 || got[0].String() != "192.168.1.0/24" {
		t.Fatalf("auto = %v, %v", got, err)
	}
	for _, bad := range []string{"8.8.8.0/24", "10.0.0.0/24", "192.168.0.0/16", "not-a-range"} {
		if _, err := Ranges(local, bad); !errors.Is(err, ErrRange) {
			t.Errorf("Ranges(%q) err = %v, want ErrRange", bad, err)
		}
	}
}

func TestScanReportsOpenPortsAndSkips(t *testing.T) {
	dial := func(_ context.Context, _, address string) (net.Conn, error) {
		if address == "192.168.1.1:80" || address == "192.168.1.2:80" {
			c, _ := net.Pipe()
			return c, nil
		}
		return nil, errors.New("refused")
	}
	got := Scan(context.Background(), []netip.Prefix{netip.MustParsePrefix("192.168.1.0/29")},
		[]netip.Addr{netip.MustParseAddr("192.168.1.2")}, Options{Ports: []int{80, 443}, Workers: 4, Timeout: time.Second, Dial: dial})
	if len(got) != 1 || got[0].Address != "192.168.1.1" || len(got[0].Ports) != 1 {
		t.Fatalf("got %+v", got)
	}
}
