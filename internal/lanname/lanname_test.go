package lanname

import (
	"context"
	"errors"
	"maps"
	"net"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/miekg/dns"
)

var (
	home   = Link{Interface: "eth0", Address: netip.MustParseAddr("192.168.1.10"), Subnet: netip.MustParsePrefix("192.168.1.0/24")}
	phone  = &net.UDPAddr{IP: net.IPv4(192, 168, 1, 50), Port: mdnsPort}
	router = &net.UDPAddr{IP: net.IPv4(192, 168, 1, 1), Port: mdnsPort}
)

type sentPacket struct {
	msg *dns.Msg
	to  string
}

type fakeConn struct {
	net.PacketConn
	mu     sync.Mutex
	sent   []sentPacket
	closed chan struct{}
	once   sync.Once
}

func newFakeConn() *fakeConn { return &fakeConn{closed: make(chan struct{})} }

func (c *fakeConn) WriteTo(b []byte, to net.Addr) (int, error) {
	m := &dns.Msg{}
	if err := m.Unpack(b); err != nil {
		return 0, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sent = append(c.sent, sentPacket{m, to.String()})
	return len(b), nil
}

func (c *fakeConn) ReadFrom([]byte) (int, net.Addr, error) {
	<-c.closed
	return 0, nil, net.ErrClosed
}

func (c *fakeConn) Close() error {
	c.once.Do(func() { close(c.closed) })
	return nil
}

func (c *fakeConn) take() []sentPacket {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := c.sent
	c.sent = nil
	return out
}

// bench is one link on a clock the test moves; its goroutines are not started.
type bench struct {
	*link
	conn *fakeConn
	at   time.Time
}

func newBench(t *testing.T, names ...string) *bench {
	t.Helper()
	b := &bench{conn: newFakeConn(), at: time.Unix(1_000, 0)}
	b.link = newLink(home, b.conn, func() time.Time { return b.at })
	b.set(names, map[netip.Addr]bool{home.Address: true}, time.Minute)
	return b
}

func (b *bench) pass(d time.Duration) {
	for end := b.at.Add(d); ; {
		wait := b.step()
		if b.at.Add(wait).After(end) {
			b.at = end
			return
		}
		b.at = b.at.Add(max(wait, time.Millisecond))
	}
}

func (b *bench) receive(t *testing.T, m *dns.Msg, from *net.UDPAddr) {
	t.Helper()
	raw, err := m.Pack()
	if err != nil {
		t.Fatal(err)
	}
	b.handle(raw, from)
}

func (b *bench) state(name string) State { return b.claims[name].state }

func ask(name string, typ uint16) *dns.Msg {
	m := &dns.Msg{Question: []dns.Question{{Name: name + ".", Qtype: typ, Qclass: dns.ClassINET}}}
	m.Id = 7
	return m
}

func record(name, ip string, ttl uint32) dns.RR {
	return &dns.A{Hdr: header(name, dns.TypeA, ttl, true), A: net.ParseIP(ip)}
}

func TestLinkClaimsBeforeItAnswers(t *testing.T) {
	b := newBench(t, "web.local")
	b.step()
	b.receive(t, ask("web.local", dns.TypeA), phone)
	if got := b.conn.take(); len(got) != 1 || got[0].msg.Response || len(got[0].msg.Ns) != 1 {
		t.Fatalf("a name still being checked must only be probed: %+v", got)
	}
	b.pass(3 * time.Second)
	var probes, announces int
	for _, p := range b.conn.take() {
		if p.msg.Response {
			announces++
		} else {
			probes++
		}
	}
	if probes != probeCount-1 || announces != announceCount || b.state("web.local") != StateAnswering {
		t.Fatalf("probes %d announces %d state %s", probes, announces, b.state("web.local"))
	}
	b.receive(t, ask("WEB.local", dns.TypeA), phone)
	got := b.conn.take()
	if len(got) != 1 || got[0].to != group.String() || got[0].msg.Answer[0].(*dns.A).A.String() != "192.168.1.10" {
		t.Fatalf("answer: %+v", got)
	}
	b.receive(t, ask("web.local", dns.TypeA), phone)
	if got := b.conn.take(); len(got) != 0 {
		t.Errorf("the same record twice within a second: %+v", got)
	}
	b.set(nil, b.own, time.Minute)
	if got := b.conn.take(); len(got) != 1 || got[0].msg.Answer[0].Header().Ttl != 0 {
		t.Errorf("a removed name must be withdrawn: %+v", got)
	}
}

func TestLinkAnswersOnlyWhatItShould(t *testing.T) {
	known := ask("web.local", dns.TypeA)
	known.Answer = []dns.RR{record("web.local", "192.168.1.10", hostTTL)}
	for name, tc := range map[string]struct {
		msg  *dns.Msg
		from *net.UDPAddr
		want int
	}{
		"other network":       {ask("web.local", dns.TypeA), &net.UDPAddr{IP: net.IPv4(203, 0, 113, 9), Port: 40000}, 0},
		"other name":          {ask("nas.local", dns.TypeA), phone, 0},
		"already known":       {known, phone, 0},
		"ipv6 has no address": {ask("web.local", dns.TypeAAAA), phone, 1},
		"ordinary resolver":   {ask("web.local", dns.TypeA), &net.UDPAddr{IP: net.IPv4(192, 168, 1, 50), Port: 40000}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, "web.local")
			b.pass(5 * time.Second)
			b.conn.take()
			b.receive(t, tc.msg, tc.from)
			got := b.conn.take()
			if len(got) != tc.want {
				t.Fatalf("%d packets: %+v", len(got), got)
			}
			if tc.want == 0 {
				return
			}
			first := got[0].msg.Answer[0].Header()
			if tc.msg.Question[0].Qtype == dns.TypeAAAA && first.Rrtype != dns.TypeNSEC {
				t.Errorf("AAAA answered with %s", dns.TypeToString[first.Rrtype])
			}
			if tc.from.Port != mdnsPort && (got[0].to != tc.from.String() || got[0].msg.Id != 7 || first.Ttl > legacyTTL || first.Class != dns.ClassINET) {
				t.Errorf("unicast answer: %+v", got[0])
			}
		})
	}
}

func TestLinkGivesWayToTheHolder(t *testing.T) {
	b := newBench(t, "nas.local")
	b.step()
	theirs := response([]dns.RR{record("nas.local", "192.168.1.1", hostTTL)})
	b.receive(t, theirs, &net.UDPAddr{IP: router.IP, Port: 40000})
	if b.state("nas.local") != StateChecking {
		t.Fatal("a response from another port is not multicast DNS")
	}
	b.receive(t, theirs, router)
	if c := b.claims["nas.local"]; c.state != StateConflict || c.holder != "192.168.1.1" {
		t.Fatalf("claim %+v", c)
	}
	b.conn.take()
	b.pass(30 * time.Second)
	if got := b.conn.take(); len(got) != 0 {
		t.Fatalf("a held name must stay quiet: %+v", got)
	}
	b.pass(2 * time.Minute)
	if b.state("nas.local") != StateAnswering {
		t.Fatalf("a free name must be taken after the wait: %s", b.state("nas.local"))
	}
	b.receive(t, theirs, router)
	if b.state("nas.local") != StateChecking {
		t.Fatalf("a late device must cause a new check: %s", b.state("nas.local"))
	}
}

func TestLinkTieBreak(t *testing.T) {
	for ip, wait := range map[string]bool{"192.168.1.200": true, "192.168.1.2": false} {
		b := newBench(t, "web.local")
		b.step()
		probe := ask("web.local", dns.TypeANY)
		probe.Ns = []dns.RR{record("web.local", ip, hostTTL)}
		b.receive(t, probe, phone)
		if got := b.claims["web.local"].probes == 0; got != wait {
			t.Errorf("%s: gave way %v, want %v", ip, got, wait)
		}
	}
}

type world struct {
	state map[string]string
	hosts []Host
	err   error
	links []Link
	conn  *fakeConn
}

func newWorld(t *testing.T) (*world, *Manager) {
	t.Helper()
	w := &world{state: map[string]string{}, links: []Link{home}, conn: newFakeConn()}
	m := NewManager(Deps{
		GetState: func(_ context.Context, k string) (string, bool, error) { v, ok := w.state[k]; return v, ok, nil },
		SetState: func(_ context.Context, k, v, _ string, _ time.Time) error { w.state[k] = v; return nil },
		Hosts:    func(context.Context) ([]Host, error) { return w.hosts, w.err },
		Links:    func() []Link { return w.links },
		Retry:    func(context.Context) time.Duration { return time.Minute },
		Listen:   func(Link) (net.PacketConn, error) { return w.conn, nil },
	})
	t.Cleanup(m.Close)
	return w, m
}

func (w *world) states(t *testing.T, m *Manager) map[string]State {
	t.Helper()
	st, err := m.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]State{}
	for _, n := range st.Names {
		out[n.Name] = n.State
	}
	return out
}

func TestManagerApproval(t *testing.T) {
	w, m := newWorld(t)
	on := true
	w.hosts = []Host{
		{Name: "web.local", App: "web"}, {Name: "router.local", App: "web"},
		{Name: "wpad.local", App: "wpad"}, {Name: "panel.local"},
		{Name: "a.b.local", App: "web"}, {Name: "web.example.com", App: "web"},
	}
	if got := w.states(t, m); got["panel.local"] != StateOff || got["web.local"] != StatePending {
		t.Fatalf("while off: %v", got)
	}
	if err := m.Update(t.Context(), Change{Enabled: &on}, "root"); err != nil {
		t.Fatal(err)
	}
	got := w.states(t, m)
	if len(got) != 5 || got["web.local"] != StatePending || got["router.local"] != StatePending || got["a.b.local"] != StateUnsupported || got["panel.local"] == StatePending {
		t.Fatalf("only root's own names may skip approval: %v", got)
	}
	if err := m.Update(t.Context(), Change{NewApps: &on}, "root"); err != nil {
		t.Fatal(err)
	}
	if got := w.states(t, m); got["web.local"] != StatePending {
		t.Fatalf("a typed <app>.local must wait: %v", got)
	}
	for _, h := range []Held{{"web.local", "web"}, {"wpad.local", "wpad"}, {"router.local", "web"}} {
		if err := m.ApproveCreated(t.Context(), h, "dev"); err != nil {
			t.Fatal(err)
		}
	}
	if got := w.states(t, m); got["web.local"] == StatePending || got["wpad.local"] != StatePending || got["router.local"] != StatePending {
		t.Fatalf("new apps: %v", got)
	}
	if err := m.Approve(t.Context(), []Held{{"router.local", "other"}}, "root"); !errors.Is(err, ErrNotCurrent) {
		t.Errorf("approval for another app: %v", err)
	}
	if err := m.Approve(t.Context(), []Held{{"a.b.local", "web"}}, "root"); !errors.Is(err, ErrUnsupported) {
		t.Errorf("unsupported: %v", err)
	}
	if err := m.Approve(t.Context(), []Held{{"router.local", "web"}}, "root"); err != nil {
		t.Fatal(err)
	}
	if got := w.states(t, m); got["router.local"] == StatePending {
		t.Fatalf("approved: %v", got)
	}

	w.hosts[1].App = "other"
	if got := w.states(t, m); got["router.local"] != StatePending {
		t.Errorf("an approval must not follow the name to another app: %v", got)
	}
	if err := m.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	w.hosts[1].App = "web"
	if got := w.states(t, m); got["router.local"] != StatePending {
		t.Errorf("a name that was given up needs a new approval: %v", got)
	}
}

func TestReservedNamesWait(t *testing.T) {
	w, m := newWorld(t)
	w.hosts = []Host{{Name: "panel.local"}}
	want := map[string]State{"panel.local": StateOff}
	for _, label := range []string{"router", "nas", "gateway", "printer", "wpad", "isatap"} {
		w.hosts = append(w.hosts, Host{Name: label + ".local"})
		want[label+".local"] = StatePending
	}
	if got := w.states(t, m); !maps.Equal(got, want) {
		t.Errorf("states: %v", got)
	}
}

func TestManagerForgetsNamesGivenUpWhileOff(t *testing.T) {
	w, m := newWorld(t)
	on, off := true, false
	web := []Host{{Name: "web.local", App: "web"}}
	w.hosts = web
	if err := m.Update(t.Context(), Change{Enabled: &on}, "root"); err != nil {
		t.Fatal(err)
	}
	if err := m.Approve(t.Context(), []Held{{"web.local", "web"}}, "root"); err != nil {
		t.Fatal(err)
	}
	if err := m.Update(t.Context(), Change{Enabled: &off}, "root"); err != nil {
		t.Fatal(err)
	}
	if got := w.states(t, m); got["web.local"] != StateOff {
		t.Fatalf("turning it off must keep the approval: %v", got)
	}
	w.hosts = nil
	if err := m.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	w.hosts = web
	if got := w.states(t, m); got["web.local"] != StatePending {
		t.Errorf("a name given up while off needs a new approval: %v", got)
	}
}

func TestManagerKeepsNamesWhenAppsCannotBeRead(t *testing.T) {
	w, m := newWorld(t)
	on, off := true, false
	w.hosts = []Host{{Name: "panel.local"}}
	if err := m.Update(t.Context(), Change{Enabled: &on}, "root"); err != nil {
		t.Fatal(err)
	}
	w.err = errors.New("busy")
	if err := m.Refresh(t.Context()); err == nil {
		t.Fatal("want the read error")
	}
	if len(m.r.names()) != 1 {
		t.Error("a failed read must not withdraw names")
	}
	w.err, w.links = nil, nil
	if err := m.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := w.states(t, m); got["panel.local"] != StateNoNetwork {
		t.Errorf("no network: %v", got)
	}
	if err := m.Update(t.Context(), Change{Enabled: &off}, "root"); err != nil {
		t.Fatal(err)
	}
	if len(m.r.names()) != 0 {
		t.Error("off must withdraw every name")
	}
}

func TestSupported(t *testing.T) {
	names := []string{"web.local", "a-1.local", "a.b.local", "*.local", "-a.local", "local", ".local", "web.lan", "we b.local"}
	got := slices.DeleteFunc(slices.Clone(names), func(n string) bool { return !Supported(n) })
	if !slices.Equal(got, names[:2]) {
		t.Errorf("supported: %v", got)
	}
}
