package monitor

import (
	"context"
	"testing"
	"time"
)

type fakeRemote map[string]struct {
	r   Result
	err error
}

func (f fakeRemote) ProbeFrom(_ context.Context, node string, _ Monitor) (Result, error) {
	return f[node].r, f[node].err
}

func TestLocationQuorum(t *testing.T) {
	ok, fail := Result{OK: true}, Result{Reason: ReasonConnect}
	remote := fakeRemote{
		"up": {r: ok}, "bad": {r: fail}, "bad2": {r: fail},
		"old": {err: ErrLocationUnsupported}, "gone": {err: ErrLocationUnreachable},
		"refused": {r: Result{Reason: ReasonBlocked}},
	}
	s := &Service{remote: remote, now: time.Now}
	cases := map[string]struct {
		locations []string
		want      string
	}{
		"majority fail":            {[]string{"bad", "bad2", "up"}, StateDown},
		"minority fail":            {[]string{"bad", "up", "up"}, StateUp},
		"tie is not down":          {[]string{"bad", "up"}, StateUp},
		"older agent alone":        {[]string{"old"}, StateUnknown},
		"older agent not counted":  {[]string{"old", "up", "up"}, StateUp},
		"too few answers":          {[]string{"old", "gone", "bad"}, StateUnknown},
		"refused target not down":  {[]string{"refused"}, StateUnknown},
		"answered majority decide": {[]string{"bad", "bad2", "gone"}, StateDown},
	}
	for name, c := range cases {
		var rows []LocationResult
		for _, l := range c.locations {
			rows = append(rows, s.probeLocation(context.Background(), Monitor{Kind: KindTCP, Timeout: time.Second}, l, nil))
		}
		if got := Quorum(rows); got != c.want {
			t.Errorf("%s: got %s want %s", name, got, c.want)
		}
	}
}

func TestLocationNodeCheckerRefusesMetadata(t *testing.T) {
	for _, private := range []string{"false", "true"} {
		t.Setenv("APP_NOTIFY_ALLOW_PRIVATE_NETWORKS", private)
		c := NewNodeChecker(Config{BodyMaxBytes: 64})
		for _, m := range []Monitor{
			{Kind: KindTCP, Timeout: time.Second, Spec: Spec{Host: "169.254.169.254", Port: 80}},
			{Kind: KindHTTP, Timeout: time.Second, Spec: Spec{URL: "http://169.254.169.254/", Method: "GET"}},
			{Kind: KindTCP, Timeout: time.Second, Spec: Spec{Host: "127.0.0.1", Port: 80}},
		} {
			if r := c.Check(context.Background(), m, nil); r.OK || r.Reason != ReasonBlocked {
				t.Errorf("private=%s %s %s: got ok=%v reason=%s", private, m.Kind, m.Spec.Host+m.Spec.URL, r.OK, r.Reason)
			}
		}
	}
}

func TestLocationValidation(t *testing.T) {
	cfg, err := ConfigFromEnv(func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	base := Monitor{Name: "n", Kind: KindTCP, Interval: time.Minute, Timeout: time.Second, Spec: Spec{Host: "example.com", Port: 443}}
	for name, c := range map[string]struct {
		mutate func(*Monitor)
		ok     bool
	}{
		"nodes":      {func(m *Monitor) { m.Spec.Locations = []string{"cp", "n1"} }, true},
		"duplicate":  {func(m *Monitor) { m.Spec.Locations = []string{"n1", "n1"} }, false},
		"too many":   {func(m *Monitor) { m.Spec.Locations = []string{"a", "b", "c", "d", "e", "f"} }, false},
		"wrong kind": {func(m *Monitor) { m.Kind, m.Spec.Locations = KindDNS, []string{"n1"}; m.Spec.Port = 0 }, false},
	} {
		m := base
		c.mutate(&m)
		if err := Validate(Normalize(m), cfg); (err == nil) != c.ok {
			t.Errorf("%s: err=%v", name, err)
		}
	}
}

func unknownTestService(t *testing.T, remote RemoteProber) *Service {
	t.Helper()
	cfg, err := ConfigFromEnv(func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	return &Service{remote: remote, now: time.Now, checker: NewChecker(cfg), batcher: NewBatcher(nil, 100), tracker: NewTracker(1, 1, nil)}
}

func TestLocationFallbackAndUnknownAlert(t *testing.T) {
	gone := struct {
		r   Result
		err error
	}{err: ErrLocationUnreachable}
	s := unknownTestService(t, fakeRemote{"a": gone, "b": gone})
	var events []bool
	s.onUnknown = func(_ Monitor, _ int, unknown bool) { events = append(events, unknown) }
	s.SetUnknownRoundsSource(func() int { return 2 })
	// Port 1 on loopback is refused by the guard unless private networks are allowed, then by the host.
	t.Setenv("APP_NOTIFY_ALLOW_PRIVATE_NETWORKS", "true")
	m := Monitor{ID: "m", Kind: KindTCP, Timeout: time.Second, Spec: Spec{Host: "127.0.0.1", Port: 1}}

	s.probeLocations(context.Background(), m, []string{"a"}, nil)
	if got := s.State("m"); got != StateDown {
		t.Fatalf("fallback vote: state %q", got)
	}
	for range 3 {
		s.probeLocations(context.Background(), m, []string{"a", "b"}, nil)
	}
	if got := s.State("m"); got != StateDown {
		t.Fatalf("confirmed down downgraded to %q", got)
	}
	if got := s.Status("m").State; got != StateDown {
		t.Fatalf("status downgraded to %q", got)
	}
	s.probeLocations(context.Background(), m, []string{"a"}, nil)
	if len(events) != 2 || !events[0] || events[1] {
		t.Fatalf("unknown events = %v", events)
	}
}

func TestLocationLocalNodeIsControlPlane(t *testing.T) {
	s := &Service{localNode: "self"}
	if got := s.canonicalLocations([]string{"self"}); usesNodes(got) {
		t.Errorf("local node alone: %v", got)
	}
	if got := s.canonicalLocations([]string{"cp", "self", "n1"}); len(got) != 2 || got[0] != Location || got[1] != "n1" {
		t.Errorf("mixed: %v", got)
	}
}
