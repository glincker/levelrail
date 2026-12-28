package api

import (
	"context"
	"net"
	"testing"

	"github.com/glincker/levelrail/internal/lanname"
)

func TestCompareAddressNeedsBothSides(t *testing.T) {
	a := lanname.SeenAddress{IP: "192.168.1.10", Subnet: "192.168.1.0/24"}
	for _, tc := range []struct {
		seen, now lanname.SeenAddress
		moved     bool
	}{
		{a, a, false},
		{a, lanname.SeenAddress{}, false},
		{lanname.SeenAddress{}, a, false},
		{a, lanname.SeenAddress{IP: "192.168.1.11", Subnet: a.Subnet}, true},
	} {
		if got := lanname.CompareAddress(tc.seen, tc.now).Moved; got != tc.moved {
			t.Errorf("Compare(%v, %v) = %v, want %v", tc.seen, tc.now, got, tc.moved)
		}
	}
}

func TestLANAddressMoveRaisesOneItem(t *testing.T) {
	rt, db := newTestRouter(t)
	rt.fixit.store = db
	ip := "192.168.1.10"
	prevNets, prevRoute := hostInterfaceNets, hostDefaultRouteIface
	hostInterfaceNets = func() map[string][]*net.IPNet {
		return map[string][]*net.IPNet{"eth0": {{IP: net.ParseIP(ip), Mask: net.CIDRMask(24, 32)}}}
	}
	hostDefaultRouteIface = func() string { return "eth0" }
	t.Cleanup(func() { hostInterfaceNets, hostDefaultRouteIface = prevNets, prevRoute })

	ctx := context.Background()
	if got := rt.lanAddressItems(ctx); len(got) != 0 {
		t.Fatalf("first look = %+v, want none", got)
	}
	ip = "192.168.1.44"
	if got := rt.lanAddressItems(ctx); len(got) != 1 || got[0].Params["to"] != ip {
		t.Fatalf("after move = %+v", got)
	}
}
