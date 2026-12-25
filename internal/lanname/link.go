package lanname

import (
	"cmp"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
	"golang.org/x/net/ipv4"
)

// Fixed by RFC 6762: probing, announcing, record lifetime and the multicast rate.
const (
	mdnsPort      = 5353
	flushBit      = 1 << 15 // cache flush in records, "unicast answer wanted" in questions
	hostTTL       = 120
	legacyTTL     = 10
	linkLocalTTL  = 255
	probeCount    = 3
	probeGap      = 250 * time.Millisecond
	announceCount = 2
	announceGap   = time.Second
	tieBreakWait  = time.Second
	repeatGap     = time.Second

	maxPacket      = 9000
	namesPerPacket = 20
	idleWait       = time.Hour
)

var group = &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: mdnsPort}

// Link is one private network this server is attached to.
type Link struct {
	Interface string
	Address   netip.Addr
	Subnet    netip.Prefix
}

func listenMulticast(l Link) (net.PacketConn, error) {
	// ref: 1cd1b2ee0f6b
	ifi, err := net.InterfaceByName(l.Interface)
	if err != nil {
		return nil, fmt.Errorf("lanname: interface %s: %w", l.Interface, err)
	}
	conn, err := net.ListenMulticastUDP("udp4", ifi, group)
	if err != nil {
		return nil, fmt.Errorf("lanname: listen on %s: %w", l.Interface, err)
	}
	p := ipv4.NewPacketConn(conn)
	// Older resolvers drop answers that could have crossed a router.
	if err := cmp.Or(p.SetMulticastTTL(linkLocalTTL), p.SetTTL(linkLocalTTL)); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("lanname: set the packet lifetime on %s: %w", l.Interface, err)
	}
	return conn, nil
}

// claim is one name on one link.
type claim struct {
	state     State
	holder    string
	probes    int
	announced int
	next      time.Time // zero: nothing to do
	sent      time.Time
}

func (c *claim) check(at time.Time) {
	c.state, c.probes, c.announced, c.next = StateChecking, 0, 0, at
}

// advance moves a due claim one step and says what to send for it.
func (c *claim) advance(now time.Time) (probe, announce bool) {
	if c.next.IsZero() || c.next.After(now) {
		return false, false
	}
	if c.state == StateConflict {
		c.check(now)
	}
	if c.state == StateChecking && c.probes < probeCount {
		c.probes++
		c.next = now.Add(probeGap)
		return true, false
	}
	c.state, c.holder, c.next = StateAnswering, "", time.Time{}
	if c.announced++; c.announced < announceCount {
		c.next = now.Add(announceGap)
	}
	return false, true
}

type link struct {
	Link
	conn net.PacketConn
	now  func() time.Time
	wake chan struct{}
	done chan struct{}

	mu     sync.Mutex
	claims map[string]*claim
	own    map[netip.Addr]bool
	retry  time.Duration
	err    error
	dead   bool
}

func newLink(l Link, conn net.PacketConn, now func() time.Time) *link {
	return &link{Link: l, conn: conn, now: now, wake: make(chan struct{}, 1), done: make(chan struct{}), claims: map[string]*claim{}}
}

func key(name string) string { return strings.ToLower(strings.TrimSuffix(name, ".")) }

func (l *link) run() {
	t := time.NewTimer(0)
	defer t.Stop()
	for {
		select {
		case <-l.done:
			return
		case <-l.wake:
		case <-t.C:
		}
		t.Reset(l.step())
	}
}

func (l *link) read() {
	buf := make([]byte, maxPacket)
	for {
		n, from, err := l.conn.ReadFrom(buf)
		if err != nil {
			l.mu.Lock()
			l.dead, l.err = true, err
			l.mu.Unlock()
			return
		}
		if udp, ok := from.(*net.UDPAddr); ok {
			l.handle(buf[:n], udp)
		}
	}
}

func (l *link) kick() {
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

// set replaces the names of the link. A name that goes away is withdrawn, so devices forget it now.
func (l *link) set(names []string, own map[netip.Addr]bool, retry time.Duration) {
	l.mu.Lock()
	l.own, l.retry = own, retry
	l.withdraw(func(name string) bool { return !slices.Contains(names, name) })
	for _, name := range names {
		if l.claims[name] == nil {
			c := &claim{}
			c.check(l.now())
			l.claims[name] = c
		}
	}
	l.mu.Unlock()
	l.kick()
}

func (l *link) withdraw(drop func(name string) bool) {
	var gone []string
	for name, c := range l.claims {
		if !drop(name) {
			continue
		}
		if c.state == StateAnswering {
			gone = append(gone, name)
		}
		delete(l.claims, name)
	}
	slices.Sort(gone)
	for part := range slices.Chunk(gone, namesPerPacket) {
		l.multicast(response(l.addresses(part, 0)))
	}
}

func (l *link) close() {
	l.mu.Lock()
	if !l.dead {
		l.withdraw(func(string) bool { return true })
	}
	l.mu.Unlock()
	close(l.done)
	_ = l.conn.Close()
}

// step sends what is due and returns how long nothing else is.
func (l *link) step() time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	var probes, announces []string
	wait := idleWait
	for _, name := range slices.Sorted(maps.Keys(l.claims)) {
		c := l.claims[name]
		probe, announce := c.advance(now)
		if probe {
			probes = append(probes, name)
		}
		if announce {
			c.sent = now
			announces = append(announces, name)
		}
		if !c.next.IsZero() {
			wait = min(wait, c.next.Sub(now))
		}
	}
	for part := range slices.Chunk(probes, namesPerPacket) {
		m := &dns.Msg{}
		for _, name := range part {
			m.Question = append(m.Question, dns.Question{Name: name + ".", Qtype: dns.TypeANY, Qclass: dns.ClassINET | flushBit})
			m.Ns = append(m.Ns, l.address(name, hostTTL, false))
		}
		l.multicast(m)
	}
	for part := range slices.Chunk(announces, namesPerPacket) {
		l.multicast(response(l.addresses(part, hostTTL)))
	}
	return max(wait, 0)
}

// handle reads one untrusted packet. The socket also gets unicast from other networks, which is dropped here.
func (l *link) handle(packet []byte, from *net.UDPAddr) {
	src, ok := netip.AddrFromSlice(from.IP.To4())
	if !ok || !l.Subnet.Contains(src) {
		return
	}
	m := &dns.Msg{}
	if m.Unpack(packet) != nil || m.Opcode != dns.OpcodeQuery || m.Rcode != dns.RcodeSuccess {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	switch {
	case !m.Response:
		l.answer(m, from, src)
	case from.Port == mdnsPort && !l.own[src]:
		l.observe(m, src)
	}
}

// observe gives way when another device already holds a name of ours.
func (l *link) observe(m *dns.Msg, src netip.Addr) {
	now := l.now()
	seen := map[string]bool{}
	for _, rr := range slices.Concat(m.Answer, m.Extra) {
		name := key(rr.Header().Name)
		c := l.claims[name]
		if c == nil || seen[name] || rr.Header().Ttl == 0 || !l.foreign(rr) {
			continue
		}
		seen[name] = true
		if c.state == StateAnswering {
			// Ask again first: only a device that defends the name takes it.
			c.check(now)
			continue
		}
		c.state, c.holder, c.next = StateConflict, src.String(), now.Add(l.retry)
	}
	if len(seen) > 0 {
		l.kick()
	}
}

func (l *link) foreign(rr dns.RR) bool {
	switch v := rr.(type) {
	case *dns.A:
		a, ok := netip.AddrFromSlice(v.A.To4())
		return ok && !l.own[a]
	case *dns.AAAA, *dns.CNAME:
		return true
	}
	return false
}

func (l *link) answer(m *dns.Msg, from *net.UDPAddr, src netip.Addr) {
	now := l.now()
	legacy := from.Port != mdnsPort
	ttl := uint32(hostTTL)
	if legacy {
		ttl = legacyTTL
	}
	out := response(nil)
	seen := map[string]bool{}
	for _, q := range m.Question {
		name, class := key(q.Name), q.Qclass&^flushBit
		c := l.claims[name]
		if c == nil || seen[name] || (class != dns.ClassINET && class != dns.ClassANY) {
			continue
		}
		seen[name] = true
		if c.state == StateChecking && !l.own[src] {
			l.tieBreak(c, name, m.Ns, now)
		}
		if c.state != StateAnswering {
			continue
		}
		if !legacy {
			// A probe is always answered, or its sender would take the name.
			if l.known(name, m.Answer) || (len(m.Ns) == 0 && now.Sub(c.sent) < repeatGap) {
				continue
			}
			c.sent = now
		}
		a, only := l.address(name, ttl, !legacy), onlyIPv4(name, ttl, !legacy)
		if q.Qtype == dns.TypeA || q.Qtype == dns.TypeANY {
			out.Answer, out.Extra = append(out.Answer, a), append(out.Extra, only)
		} else {
			out.Answer, out.Extra = append(out.Answer, only), append(out.Extra, a)
		}
	}
	switch {
	case len(out.Answer) == 0:
	case legacy:
		// An ordinary resolver sent this from its own port and expects its question back.
		out.Id, out.Question = m.Id, m.Question
		l.send(out, from)
	default:
		l.multicast(out)
	}
}

// tieBreak settles two devices checking one name at the same time: the higher address wins.
func (l *link) tieBreak(c *claim, name string, ns []dns.RR, now time.Time) {
	for _, rr := range ns {
		a, ok := rr.(*dns.A)
		if !ok || key(a.Hdr.Name) != name {
			continue
		}
		if theirs, ok := netip.AddrFromSlice(a.A.To4()); ok && !l.own[theirs] && l.Address.Less(theirs) {
			c.check(now.Add(tieBreakWait))
			l.kick()
			return
		}
	}
}

// known reports that the asker already holds our record for long enough.
func (l *link) known(name string, answers []dns.RR) bool {
	return slices.ContainsFunc(answers, func(rr dns.RR) bool {
		a, ok := rr.(*dns.A)
		return ok && key(a.Hdr.Name) == name && a.Hdr.Ttl >= hostTTL/2 && a.A.Equal(l.Address.AsSlice())
	})
}

func response(answer []dns.RR) *dns.Msg {
	m := &dns.Msg{Answer: answer}
	m.Response, m.Authoritative = true, true
	return m
}

func header(name string, typ uint16, ttl uint32, flush bool) dns.RR_Header {
	class := uint16(dns.ClassINET)
	if flush {
		class |= flushBit
	}
	return dns.RR_Header{Name: name + ".", Rrtype: typ, Class: class, Ttl: ttl}
}

func (l *link) address(name string, ttl uint32, flush bool) dns.RR {
	return &dns.A{Hdr: header(name, dns.TypeA, ttl, flush), A: l.Address.AsSlice()}
}

func (l *link) addresses(names []string, ttl uint32) []dns.RR {
	out := make([]dns.RR, 0, len(names))
	for _, name := range names {
		out = append(out, l.address(name, ttl, true))
	}
	return out
}

// onlyIPv4 tells devices at once that there is no IPv6 address, so they do not wait for one.
func onlyIPv4(name string, ttl uint32, flush bool) dns.RR {
	return &dns.NSEC{Hdr: header(name, dns.TypeNSEC, ttl, flush), NextDomain: name + ".", TypeBitMap: []uint16{dns.TypeA}}
}

func (l *link) multicast(m *dns.Msg) { l.send(m, group) }

func (l *link) send(m *dns.Msg, to net.Addr) {
	m.Compress = true
	b, err := m.Pack()
	if err == nil {
		_, err = l.conn.WriteTo(b, to)
	}
	l.err = err
}
