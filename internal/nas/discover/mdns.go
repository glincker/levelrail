package discover

import (
	"context"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/miekg/dns"
)

const (
	mdnsPort = 5353
	// unicastResponse is the top bit of the question class (RFC 6762 5.4).
	unicastResponse = 1 << 15
	maxPacket       = 9000
	maxPackets      = 2048
	maxNameRunes    = 63
)

var mdnsGroup = &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: mdnsPort}

// listenUDP uses an ephemeral port, so no 5353 bind or group join is needed.
func listenUDP(ctx context.Context, local net.IP) (net.PacketConn, error) {
	// ref: ae4104e58521
	var lc net.ListenConfig
	return lc.ListenPacket(ctx, "udp4", net.JoinHostPort(local.String(), "0"))
}

func query() ([]byte, error) {
	types := []string{deviceInfoType}
	for _, s := range services {
		if s.mdnsType != "" {
			types = append(types, s.mdnsType)
		}
	}
	m := &dns.Msg{}
	m.Id = dns.Id()
	for _, t := range types {
		m.Question = append(m.Question, dns.Question{Name: t + ".local.", Qtype: dns.TypePTR, Qclass: dns.ClassINET | unicastResponse})
	}
	return m.Pack()
}

// browse sends one query on t and records the answers until the window closes.
// A network that refuses multicast just yields nothing: the port probe still runs.
func browse(ctx context.Context, o Options, t target, f *found) {
	msg, err := query()
	if err != nil {
		return
	}
	conn, err := o.Listen(ctx, net.IP(t.local.AsSlice()))
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	deadline := time.Now().Add(o.MDNSWindow)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	defer stop()
	if conn.SetDeadline(deadline) != nil {
		return
	}
	if _, err := conn.WriteTo(msg, mdnsGroup); err != nil {
		return
	}
	buf := make([]byte, maxPacket)
	for range maxPackets {
		n, from, err := conn.ReadFrom(buf)
		if err != nil {
			return
		}
		udp, ok := from.(*net.UDPAddr)
		if !ok {
			continue
		}
		src, ok := netip.AddrFromSlice(udp.IP.To4())
		if ok && t.prefix.Contains(src) {
			record(buf[:n], src, t.prefix, f)
		}
	}
}

// record reads one untrusted response. Addresses outside prefix are never trusted.
func record(packet []byte, src netip.Addr, prefix netip.Prefix, f *found) {
	m := &dns.Msg{}
	if m.Unpack(packet) != nil || !m.Response {
		return
	}
	rrs := append(append([]dns.RR{}, m.Answer...), m.Extra...)
	targetOf := map[string]string{}
	addrOf := map[string]netip.Addr{}
	texts := map[string][]string{}
	for _, rr := range rrs {
		key := strings.ToLower(rr.Header().Name)
		switch v := rr.(type) {
		case *dns.SRV:
			targetOf[key] = v.Target
		case *dns.A:
			if a, ok := netip.AddrFromSlice(v.A.To4()); ok && prefix.Contains(a) {
				addrOf[key] = a
			}
		case *dns.TXT:
			texts[key] = v.Txt
		}
	}
	seen := map[string]bool{}
	add := func(instance string) {
		key := strings.ToLower(instance)
		labels := dns.SplitDomainName(instance)
		if seen[key] || len(labels) < 4 {
			return
		}
		seen[key] = true
		kind := strings.ToLower(labels[len(labels)-3] + "." + labels[len(labels)-2])
		serviceID := ""
		for _, s := range services {
			if s.mdnsType == kind {
				serviceID = s.id
			}
		}
		if serviceID == "" && kind != deviceInfoType {
			return
		}
		ip, ok := addrOf[strings.ToLower(targetOf[key])]
		if !ok {
			ip = src
		}
		name := cleanName(labels[0])
		f.add(ip, name, vendorOf(append([]string{name, targetOf[key]}, texts[key]...)...), serviceID)
	}
	for _, rr := range rrs {
		switch v := rr.(type) {
		case *dns.PTR:
			add(v.Ptr)
		case *dns.SRV, *dns.TXT:
			add(rr.Header().Name)
		}
	}
}

// cleanName decodes a presentation format label and drops control and format characters.
func cleanName(label string) string {
	raw := make([]byte, 0, len(label))
	for i := 0; i < len(label); i++ {
		c := label[i]
		if c == '\\' && i+1 < len(label) {
			if i+3 < len(label) {
				if n, err := strconv.ParseUint(label[i+1:i+4], 10, 8); err == nil {
					raw = append(raw, byte(n))
					i += 3
					continue
				}
			}
			i++
			c = label[i]
		}
		raw = append(raw, c)
	}
	out := make([]rune, 0, maxNameRunes)
	for _, r := range strings.ToValidUTF8(string(raw), "") {
		if unicode.IsPrint(r) && len(out) < maxNameRunes {
			out = append(out, r)
		}
	}
	return strings.TrimSpace(string(out))
}
