package monitor

import (
	"context"
	"net"
	"net/netip"
	"testing"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"

	"github.com/glincker/levelrail/kit/netguard"
)

func TestDNSCheckRefusesInternalOnlyNames(t *testing.T) {
	t.Setenv(netguard.AllowPrivateEnv, "")
	c := NewChecker(Config{})
	for host, wantOK := range map[string]bool{"10.0.0.5": false, "127.0.0.1": false, "169.254.169.254": false, "8.8.8.8": true} {
		var res Result
		c.checkDNS(context.Background(), Monitor{Spec: Spec{Host: host}}, &res)
		if res.OK != wantOK || (!wantOK && res.Reason != ReasonBlocked) {
			t.Errorf("%s: ok = %v, reason = %q, want ok %v", host, res.OK, res.Reason, wantOK)
		}
	}
}

func TestIsOwnEchoReply(t *testing.T) {
	dst := netip.MustParseAddr("203.0.113.7")
	payload := []byte("0123456789abcdef")
	reply := func(typ icmp.Type, data string) *icmp.Message {
		return &icmp.Message{Type: typ, Body: &icmp.Echo{ID: 9, Seq: 1, Data: []byte(data)}}
	}
	udp := &net.UDPAddr{IP: net.ParseIP("203.0.113.7")}
	tests := []struct {
		name string
		msg  *icmp.Message
		from net.Addr
		want bool
	}{
		{"own reply, datagram socket", reply(ipv4.ICMPTypeEchoReply, string(payload)), udp, true},
		{"own reply, raw socket", reply(ipv4.ICMPTypeEchoReply, string(payload)), &net.IPAddr{IP: udp.IP}, true},
		{"another probe's payload", reply(ipv4.ICMPTypeEchoReply, "levelrail"), udp, false},
		{"another host", reply(ipv4.ICMPTypeEchoReply, string(payload)), &net.UDPAddr{IP: net.ParseIP("203.0.113.8")}, false},
		{"own request", reply(ipv4.ICMPTypeEcho, string(payload)), udp, false},
		{"unknown sender", reply(ipv4.ICMPTypeEchoReply, string(payload)), nil, false},
	}
	for _, tc := range tests {
		if got := isOwnEchoReply(tc.msg, tc.from, dst, payload); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestHostOnlyKindsValidateAndResolve(t *testing.T) {
	cfg := Config{MinIntervalTCP: 30 * time.Second, MaxTimeout: 30 * time.Second}
	for _, kind := range []string{KindDNS, KindPing} {
		m := Normalize(Monitor{Name: "n", Kind: kind, Interval: time.Minute, Timeout: 5 * time.Second, Spec: Spec{Host: "example.com"}})
		if err := Validate(m, cfg); err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		m.Spec.Host = "example.com:53"
		if err := Validate(m, cfg); err == nil {
			t.Fatalf("%s: host with a port must be refused", kind)
		}
	}
	t.Setenv(netguard.AllowPrivateEnv, "true")
	c := NewChecker(Config{})
	var res Result
	c.checkDNS(context.Background(), Monitor{Spec: Spec{Host: "localhost"}}, &res)
	if !res.OK {
		t.Fatalf("localhost should resolve, reason %q", res.Reason)
	}
}
