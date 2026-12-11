package discover

import (
	"context"
	"errors"
	"net"
	"os"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miekg/dns"
)

func ipnet(cidr string) *net.IPNet {
	ip, n, err := net.ParseCIDR(cidr)
	if err != nil {
		panic(err)
	}
	return &net.IPNet{IP: ip, Mask: n.Mask}
}

func reply(t *testing.T, records ...string) []byte {
	t.Helper()
	m := &dns.Msg{}
	m.Response = true
	for _, s := range records {
		rr, err := dns.NewRR(s)
		if err != nil {
			t.Fatal(err)
		}
		m.Answer = append(m.Answer, rr)
	}
	b, err := m.Pack()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type fakeMDNS struct {
	net.PacketConn
	from    net.IP
	packets [][]byte
}

func (c *fakeMDNS) SetDeadline(time.Time) error               { return nil }
func (c *fakeMDNS) Close() error                              { return nil }
func (c *fakeMDNS) WriteTo(b []byte, _ net.Addr) (int, error) { return len(b), nil }
func (c *fakeMDNS) ReadFrom(b []byte) (int, net.Addr, error) {
	if len(c.packets) == 0 {
		return 0, nil, os.ErrDeadlineExceeded
	}
	n := copy(b, c.packets[0])
	c.packets = c.packets[1:]
	return n, &net.UDPAddr{IP: c.from, Port: mdnsPort}, nil
}

func TestScanMergesMDNSAndProbe(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	good := reply(t,
		`_smb._tcp.local. 10 IN PTR My\032NAS._smb._tcp.local.`,
		`My\032NAS._smb._tcp.local. 10 IN SRV 0 0 445 box.local.`,
		`My\032NAS._smb._tcp.local. 10 IN TXT "vendor=Synology"`,
		`box.local. 10 IN A 192.168.1.9`,
	)
	// An address outside the subnet falls back to the sender.
	spoof := reply(t,
		`x._ssh._tcp.local. 10 IN SRV 0 0 22 evil.local.`,
		`evil.local. 10 IN A 8.8.8.8`,
	)
	open := map[string]bool{"192.168.1.9:2049": true, "192.168.1.20:2375": true, "192.168.1.5:22": true}

	res := Scan(context.Background(), Options{
		Interfaces: []*net.IPNet{ipnet("192.168.1.5/16"), ipnet("8.8.4.4/24")},
		Dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if !open[addr] {
				return nil, errors.New("refused")
			}
			return (&net.Dialer{}).DialContext(ctx, network, ln.Addr().String())
		},
		Listen: func(context.Context, net.IP) (net.PacketConn, error) {
			return &fakeMDNS{from: net.IPv4(192, 168, 1, 30), packets: [][]byte{good, good[:len(good)/2], []byte("garbage"), spoof}}, nil
		},
	})

	want := []Host{
		{IP: "192.168.1.9", Name: "My NAS", Vendor: "synology", Services: []string{ServiceSMB, ServiceNFS}},
		{IP: "192.168.1.20", Services: []string{ServiceDockerAPI}},
		{IP: "192.168.1.30", Name: "x", Services: []string{ServiceSSH}},
	}
	if !slices.EqualFunc(res.Hosts, want, func(a, b Host) bool {
		return a.IP == b.IP && a.Name == b.Name && a.Vendor == b.Vendor && slices.Equal(a.Services, b.Services)
	}) {
		t.Errorf("hosts = %+v, want %+v", res.Hosts, want)
	}
	if !slices.Equal(res.Subnets, []string{"192.168.1.0/24"}) || res.Truncated || res.Incomplete {
		t.Errorf("result = %+v", res)
	}
}

func TestScanCapsAddresses(t *testing.T) {
	var dials atomic.Int64
	res := Scan(context.Background(), Options{
		Interfaces: []*net.IPNet{ipnet("10.0.0.1/24"), ipnet("10.1.0.1/24")},
		MaxHosts:   300,
		Dial: func(context.Context, string, string) (net.Conn, error) {
			dials.Add(1)
			return nil, errors.New("refused")
		},
		Listen: func(context.Context, net.IP) (net.PacketConn, error) { return nil, errors.New("no multicast") },
	})
	if !res.Truncated || dials.Load() != int64(300*len(services)) {
		t.Errorf("truncated = %v, dials = %d", res.Truncated, dials.Load())
	}
}

func TestCleanName(t *testing.T) {
	if got := cleanName("a\\.b\\027\\226\\128\\174c"); got != "a.bc" {
		t.Errorf("cleanName = %q", got)
	}
}
