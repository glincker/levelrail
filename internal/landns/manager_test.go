package landns

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// dropAdds performs a rewrite add but answers like a proxy that lost the reply.
type dropAdds struct {
	*fakeServers
	drop, down bool
	// cut cancels the request after the first write.
	cut context.CancelFunc
	// refuse answers this status to a write for the name.
	refuse map[string]int
}

func (d *dropAdds) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if d.down {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/control/rewrite/") && r.Method == http.MethodPost {
		raw, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(raw))
		for name, code := range d.refuse {
			if strings.Contains(string(raw), `"`+name+`"`) {
				w.WriteHeader(code)
				return
			}
		}
	}
	if d.cut != nil && strings.HasSuffix(r.URL.Path, "/create") {
		d.fakeServers.ServeHTTP(w, r)
		d.cut()
		d.cut = nil
		return
	}
	if d.drop && strings.HasSuffix(r.URL.Path, "/add") {
		d.fakeServers.ServeHTTP(httptest.NewRecorder(), r)
		w.WriteHeader(http.StatusGatewayTimeout)
		return
	}
	d.fakeServers.ServeHTTP(w, r)
}

type rig struct {
	m      *Manager
	srv    *dropAdds
	url    string
	kind   Kind
	addr   string
	hosts  []string // generated names
	custom []Host
	state  map[string]string
	secret string
	keep   error // what deleting the credential answers
	runs   []Run
}

func newRig(t *testing.T, records ...string) *rig {
	t.Helper()
	g := &rig{srv: &dropAdds{fakeServers: &fakeServers{records: records, zones: map[string]string{}}}, kind: KindAdGuard, addr: "10.0.0.5", state: map[string]string{}}
	srv := httptest.NewServer(g.srv)
	t.Cleanup(srv.Close)
	g.url = srv.URL
	g.m = NewManager(Deps{
		GetState:      func(_ context.Context, k string) (string, bool, error) { v, ok := g.state[k]; return v, ok, nil },
		SetState:      func(_ context.Context, k, v, _ string, _ time.Time) error { g.state[k] = v; return nil },
		SetSecret:     func(_ context.Context, _, _, v string) error { g.secret = v; return nil },
		ResolveSecret: func(context.Context, string, string) (string, error) { return g.secret, nil },
		DeleteSecrets: func(context.Context, string) error {
			if g.keep == nil {
				g.secret = ""
			}
			return g.keep
		},
		HTTP: func() *http.Client { return srv.Client() },
		Hosts: func(context.Context) ([]Host, error) {
			out := slices.Clone(g.custom)
			for _, h := range g.hosts {
				out = append(out, Host{Name: h, App: "app", Auto: true})
			}
			return out, nil
		},
		Address: func(context.Context) string { return g.addr },
		Done:    func(_ context.Context, _ Settings, r Run) { g.runs = append(g.runs, r) },
	})
	return g
}

func (g *rig) connect(t *testing.T) Result {
	t.Helper()
	in := Connection{Settings: Settings{Kind: g.kind, URL: g.url, Username: "admin", Zone: "home.arpa"}, Secret: validKey}
	p, err := g.m.Connect(t.Context(), in, Confirm{})
	if err != nil || !p.DryRun || g.secret != "" || len(g.state) != 0 {
		t.Fatalf("preview must not save: %+v %v %v", p, err, g.state)
	}
	res, err := g.m.Connect(t.Context(), in, Confirm{Confirm: true, Hash: p.Plan.Hash, Actor: "ann"})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestManagerFollowsAppsAndLeavesHandMadeEntries(t *testing.T) {
	g := newRig(t, "nas.home.arpa 10.0.0.9", "same.home.arpa 10.0.0.5")
	g.hosts = []string{"app.home.arpa", "nas.home.arpa", "same.home.arpa", "*.home.arpa", "shop.example.com"}
	res := g.connect(t)
	if len(res.Run.Added) != 1 || res.Run.Error != "" || len(res.Plan.Conflicts) != 1 || len(res.Plan.Present) != 1 || !slices.Equal(res.Plan.Skipped, []string{"*.home.arpa"}) {
		t.Fatalf("connect: %+v", res)
	}
	g.hosts = nil
	if err := g.m.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
	if want := []string{"nas.home.arpa 10.0.0.9", "same.home.arpa 10.0.0.5"}; !slices.Equal(g.srv.records, want) {
		t.Errorf("records %v", g.srv.records)
	}
	if last := g.runs[len(g.runs)-1]; last.Trigger != TriggerSchedule || last.Actor != "ann" || len(last.Removed) != 1 {
		t.Errorf("run %+v", last)
	}
}

func TestLostWriteAnswerDoesNotOrphanTheRecord(t *testing.T) {
	g := newRig(t)
	g.hosts, g.srv.drop = []string{"app.home.arpa"}, true
	if res := g.connect(t); res.Run.Error == "" || len(res.Run.Added) != 0 {
		t.Fatalf("run %+v", res.Run)
	}
	if len(g.srv.records) != 1 {
		t.Fatalf("records %v", g.srv.records)
	}
	g.srv.drop, g.hosts = false, nil
	if err := g.m.Tick(t.Context()); err != nil || len(g.srv.records) != 0 {
		t.Errorf("left %v %v", g.srv.records, err)
	}
}

func TestConfirmRefusesAChangedPlanAndDisconnectCleansUp(t *testing.T) {
	g := newRig(t)
	g.hosts = []string{"app.home.arpa"}
	g.connect(t)
	p, err := g.m.Disconnect(t.Context(), Confirm{}, false)
	if err != nil || len(p.Plan.Remove) != 1 {
		t.Fatalf("preview %+v %v", p, err)
	}
	g.hosts = append(g.hosts, "two.home.arpa")
	if err := g.m.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
	if res, err := g.m.Disconnect(t.Context(), Confirm{Confirm: true, Hash: p.Plan.Hash}, false); !errors.Is(err, ErrPlanChanged) || len(res.Plan.Remove) != 2 || len(g.srv.records) != 2 {
		t.Fatalf("stale plan: %+v %v", res, err)
	}
	other := Connection{Settings: Settings{Kind: KindPiHole, URL: g.url, Zone: "home.arpa"}, Secret: validKey}
	if _, err := g.m.Connect(t.Context(), other, Confirm{}); !errors.Is(err, ErrOtherServer) {
		t.Errorf("switch server: %v", err)
	}
	g.srv.down = true
	if _, err := g.m.Disconnect(t.Context(), Confirm{}, false); !errors.Is(err, ErrServer) {
		t.Errorf("down: %v", err)
	}
	if res, err := g.m.Disconnect(t.Context(), Confirm{}, true); err != nil || len(res.Leftover) != 2 || g.secret == "" {
		t.Errorf("force preview: %+v %v", res, err)
	}
	g.srv.down = false
	p, _ = g.m.Disconnect(t.Context(), Confirm{}, false)
	if _, err := g.m.Disconnect(t.Context(), Confirm{Confirm: true, Hash: p.Plan.Hash}, false); err != nil || len(g.srv.records) != 0 || g.secret != "" {
		t.Errorf("disconnect: %v %v", err, g.srv.records)
	}
}

func TestOnlyApprovedNamesArePublishedOnTheirOwn(t *testing.T) {
	g := newRig(t)
	g.hosts = []string{"app.home.arpa"}
	g.connect(t)
	g.custom = []Host{{Name: "router.home.arpa", App: "evil"}}
	tick := func(want ...string) Run {
		t.Helper()
		if err := g.m.Tick(t.Context()); err != nil || !slices.Equal(g.srv.records, want) {
			t.Fatalf("records %v, want %v (%v)", g.srv.records, want, err)
		}
		st, _ := g.m.Status(t.Context())
		return *st.LastRun
	}
	if run := tick("app.home.arpa 10.0.0.5"); !slices.Equal(run.Pending, []Held{{"router.home.arpa", "evil"}}) {
		t.Fatalf("pending %+v", run.Pending)
	}
	p, err := g.m.Sync(t.Context(), Confirm{})
	if err != nil || len(p.Plan.Add) != 1 || len(p.Plan.Pending) != 1 {
		t.Fatalf("preview %+v %v", p, err)
	}
	if _, err := g.m.Sync(t.Context(), Confirm{Confirm: true, Hash: p.Plan.Hash}); err != nil {
		t.Fatal(err)
	}
	if run := tick("app.home.arpa 10.0.0.5", "router.home.arpa 10.0.0.5"); len(run.Pending) != 0 {
		t.Errorf("approved name still pending: %+v", run.Pending)
	}
	// The approval was for that app, not for whoever takes the name next.
	g.custom[0].App = "other"
	if run := tick("app.home.arpa 10.0.0.5"); len(run.Pending) != 1 {
		t.Errorf("new owner: %+v", run.Pending)
	}
}

func TestTechnitiumZonesArePlanned(t *testing.T) {
	g := newRig(t)
	g.kind, g.hosts = KindTechnitium, []string{"app.home.arpa", "home.arpa"}
	res := g.connect(t)
	if !slices.Equal(res.Plan.NewZones, []string{"app.home.arpa"}) || len(res.Plan.Conflicts) != 1 || res.Plan.Conflicts[0].Name != "home.arpa" || res.Run.Error != "" {
		t.Fatalf("connect: %+v", res)
	}
	if _, made := g.srv.zones["home.arpa"]; made || len(g.srv.zones) != 1 {
		t.Fatalf("zones %v", g.srv.zones)
	}
	g.addr = "10.0.0.6"
	p, err := g.m.Sync(t.Context(), Confirm{})
	if err != nil || len(p.Plan.NewZones) != 0 {
		t.Fatalf("a new address keeps the zone: %+v %v", p.Plan, err)
	}
	// Somebody creates the zone, so the confirmed plan is no longer the shown one.
	g.srv.zones["home.arpa"] = ""
	if _, err := g.m.Sync(t.Context(), Confirm{Confirm: true, Hash: p.Plan.Hash}); !errors.Is(err, ErrPlanChanged) {
		t.Errorf("zone change: %v", err)
	}
	delete(g.srv.zones, "home.arpa")
	if err := g.m.Tick(t.Context()); err != nil || !slices.Equal(g.srv.records, []string{"app.home.arpa 10.0.0.6"}) {
		t.Errorf("new address: %v %v", g.srv.records, err)
	}
	// An empty zone somebody else made stays, and zones outside the connected one are not read.
	g.srv.zones["other.home.arpa"], g.srv.zones["example.com"], g.hosts = "", "", nil
	if err := g.m.Tick(t.Context()); err != nil || len(g.srv.zones) != 2 || len(g.srv.records) != 0 || g.state[zonesKey] != "[]" {
		t.Errorf("cleanup: %v %v %v", g.srv.zones, g.state[zonesKey], err)
	}
	if slices.Contains(g.srv.read, "example.com") || !slices.Contains(g.srv.read, "other.home.arpa") {
		t.Errorf("read %v", g.srv.read)
	}
}

func TestOnlyAServerFailureStopsARun(t *testing.T) {
	g := newRig(t)
	g.hosts, g.srv.refuse = []string{"a.home.arpa", "b.home.arpa", "c.home.arpa"}, map[string]int{"a.home.arpa": 400}
	if res := g.connect(t); res.Run.Error == "" || len(res.Run.Added) != 2 {
		t.Fatalf("refused: %+v", res.Run)
	}
	if err := g.m.Tick(t.Context()); err != nil {
		t.Errorf("one refused record must not slow the schedule: %v", err)
	}
	// The old value cannot be removed, so the new one is not added next to it.
	g.addr, g.srv.refuse = "10.0.0.6", map[string]int{"b.home.arpa": 400}
	_ = g.m.Tick(t.Context())
	if want := []string{"b.home.arpa 10.0.0.5", "a.home.arpa 10.0.0.6", "c.home.arpa 10.0.0.6"}; !slices.Equal(g.srv.records, want) {
		t.Errorf("refused removal: %v", g.srv.records)
	}
	g.hosts, g.srv.refuse = append(g.hosts, "d.home.arpa", "e.home.arpa"), map[string]int{"b.home.arpa": 400, "d.home.arpa": 401}
	if err := g.m.Tick(t.Context()); !errors.Is(err, ErrUnauthorized) || slices.Contains(g.srv.records, "e.home.arpa 10.0.0.6") {
		t.Errorf("unauthorized must stop: %v %v", err, g.srv.records)
	}
}

func TestStoredCredentialStaysWithItsServer(t *testing.T) {
	g := newRig(t)
	g.connect(t)
	saved := g.state[stateKey]
	for _, change := range [][2]string{{`"adguard"`, `"technitium"`}, {g.url, "http://192.0.2.1"}, {`"admin"`, `"root"`}} {
		g.state[stateKey] = strings.Replace(saved, change[0], change[1], 1)
		if err := g.m.Tick(t.Context()); !errors.Is(err, ErrOtherCredential) || strings.Contains(err.Error(), validKey) {
			t.Errorf("%s: %v", change[1], err)
		}
	}
}

func TestDisconnectCanRetryDeletingTheCredential(t *testing.T) {
	g := newRig(t)
	g.connect(t)
	g.keep = errors.New("store is busy")
	disconnect := func() (Result, error) {
		p, err := g.m.Disconnect(t.Context(), Confirm{}, false)
		if err != nil {
			t.Fatal(err)
		}
		return g.m.Disconnect(t.Context(), Confirm{Confirm: true, Hash: p.Plan.Hash}, false)
	}
	res, err := disconnect()
	if _, connected, _ := g.m.Connected(t.Context()); err == nil || res.Run == nil || !connected {
		t.Fatalf("the connection must stay while its credential does: %v %v", connected, err)
	}
	g.keep = nil
	if _, err := disconnect(); err != nil || g.secret != "" || g.state[stateKey] != "" {
		t.Errorf("retry: %v", err)
	}
}

func TestAZoneIsRemovedWhenItsRecordWasNotWritten(t *testing.T) {
	g := newRig(t)
	g.kind = KindTechnitium
	g.connect(t)
	g.hosts = []string{"app.home.arpa"}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	g.srv.cut = cancel
	if err := g.m.Tick(ctx); err == nil || len(g.srv.zones) != 0 || g.state[zonesKey] != "[]" {
		t.Errorf("cancelled after the zone: %v %v %v", err, g.srv.zones, g.state[zonesKey])
	}
	// The zone was made and nothing after it answered: the next run removes it.
	g.srv.zones["app.home.arpa"], g.state[zonesKey], g.hosts = "", `["app.home.arpa"]`, nil
	if err := g.m.Tick(t.Context()); err != nil || len(g.srv.zones) != 0 {
		t.Errorf("left from an earlier run: %v %v", err, g.srv.zones)
	}
}

func TestForcedDisconnectForgetsAServerThatRefuses(t *testing.T) {
	g := newRig(t)
	g.hosts = []string{"a.home.arpa", "b.home.arpa"}
	g.connect(t)
	g.srv.refuse = map[string]int{"a.home.arpa": 400}
	for _, force := range []bool{false, true} {
		p, err := g.m.Disconnect(t.Context(), Confirm{}, force)
		if err != nil {
			t.Fatal(err)
		}
		res, err := g.m.Disconnect(t.Context(), Confirm{Confirm: true, Hash: p.Plan.Hash}, force)
		_, connected, _ := g.m.Connected(t.Context())
		if err != nil || res.Run.Error == "" || connected == force {
			t.Fatalf("force %v: connected %v, %+v %v", force, connected, res, err)
		}
		if force && (len(res.Leftover) != 1 || res.Leftover[0].Name != "a.home.arpa" || g.secret != "") {
			t.Errorf("leftover %+v", res.Leftover)
		}
	}
}

func TestProxyDiscoveryNamesAlwaysWait(t *testing.T) {
	g := newRig(t)
	g.connect(t)
	g.hosts = []string{"app.home.arpa", "isatap.home.arpa", "WPAD.home.arpa"}
	if err := g.m.Tick(t.Context()); err != nil || !slices.Equal(g.srv.records, []string{"app.home.arpa 10.0.0.5"}) {
		t.Errorf("records %v %v", g.srv.records, err)
	}
	if st, _ := g.m.Status(t.Context()); len(st.LastRun.Pending) != 2 {
		t.Errorf("pending %+v", st.LastRun.Pending)
	}
}
