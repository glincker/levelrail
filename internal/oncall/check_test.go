package oncall

import (
	"context"
	"errors"
	"testing"
	"time"
)

type deadChannel struct {
	dead map[string]bool
	got  []string
}

func (d *deadChannel) Notify(_ context.Context, n Notice) error {
	if d.dead[n.ChannelID] {
		return errors.New("channel disabled")
	}
	d.got = append(d.got, n.ChannelID)
	return nil
}

func TestEscalatorFailedStepDoesNotStopLaterSteps(t *testing.T) {
	s := sched(HandoffWeekly, "UTC")
	s.Members = []Member{{UserID: "ann", ChannelID: "ch-ann"}}
	s.Steps = []Step{{Target: TargetOnCall}, {AfterMinutes: 10, Target: TargetChannel, ChannelID: "ch-team"}}
	since := time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC)
	n := &deadChannel{dead: map[string]bool{"ch-ann": true}}
	e := &Escalator{Store: &fakeStore{s: []Schedule{s}, sent: map[string]bool{}},
		Alerts: fakeAlerts{[]Firing{{RuleID: "r1", Since: since}}}, Acks: fakeAcks{}, Notifier: n,
		Now: func() time.Time { return since.Add(15 * time.Minute) }}

	for range 2 {
		if err := e.Check(context.Background()); err == nil {
			t.Fatal("a failed step must stay an error")
		}
	}
	if len(n.got) != 1 || n.got[0] != "ch-team" {
		t.Fatalf("delivered = %v, want ch-team once", n.got)
	}
	n.dead = nil
	for range 2 {
		if err := e.Check(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if len(n.got) != 2 || n.got[1] != "ch-ann" {
		t.Fatalf("delivered = %v, want the repaired step once", n.got)
	}
}

func TestCheck(t *testing.T) {
	dir := NewDirectory()
	dir.AddPerson("user_ann", "ann@example.test", "Ann")
	dir.AddPerson("user_bob")
	dir.Channels["ok"] = ChannelState{Name: "team", Enabled: true}
	dir.Channels["off"] = ChannelState{Name: "old", Enabled: false}
	from := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)
	until := from.AddDate(0, 0, 14)
	base := func(mut func(*Schedule)) Schedule {
		s := sched(HandoffWeekly, "UTC")
		s.DefaultChannelID = "ok"
		s.Members = []Member{{UserID: "user_ann"}, {UserID: "user_bob"}}
		s.Steps = []Step{{Target: TargetOnCall}}
		mut(&s)
		return s
	}
	wed := time.Date(2026, 1, 7, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name    string
		s       Schedule
		verdict string
		code    string
		spans   int
	}{
		{"healthy", base(func(*Schedule) {}), VerdictReaches, "", 0},
		{"name typed by hand matches", base(func(s *Schedule) { s.Members = []Member{{UserID: "ann"}} }), VerdictReaches, "", 0},
		{"removed person second week", base(func(s *Schedule) { s.Members[1].UserID = "user_gone" }), VerdictNobody, IssuePersonRemoved, 1},
		{"unknown name warns only", base(func(s *Schedule) { s.Members = []Member{{UserID: "zed"}} }), VerdictReaches, IssuePersonUnknown, 1},
		{"disabled first, later works", base(func(s *Schedule) {
			s.Members = []Member{{UserID: "user_ann", ChannelID: "off"}}
			s.Steps = append(s.Steps, Step{AfterMinutes: 5, Target: TargetChannel, ChannelID: "ok"})
		}), VerdictLate, IssueChannelDisabled, 1},
		{"single person with next", base(func(s *Schedule) {
			s.Members, s.DefaultChannelID = []Member{{UserID: "user_ann"}}, ""
			s.Steps = []Step{{Target: TargetNext}}
		}), VerdictNobody, IssueNoNext, 1},
		{"empty rotation", base(func(s *Schedule) { s.Members = nil }), VerdictNobody, IssueEmptyRotation, 1},
		{"override mid week", base(func(s *Schedule) {
			s.Overrides = []Override{{UserID: "user_gone", StartsAt: wed, EndsAt: wed.Add(24 * time.Hour)}}
		}), VerdictNobody, IssuePersonRemoved, 1},
		{"daily", base(func(s *Schedule) { s.Handoff, s.Members[1].UserID = HandoffDaily, "user_gone" }), VerdictNobody, IssuePersonRemoved, 7},
	}
	for _, c := range cases {
		got, err := Check(c.s, dir, from, until)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got.Verdict != c.verdict || len(got.Spans) != c.spans {
			t.Errorf("%s: verdict=%s spans=%d, want %s %d", c.name, got.Verdict, len(got.Spans), c.verdict, c.spans)
			continue
		}
		if c.code == "" {
			continue
		}
		found := false
		for _, i := range got.Spans[0].Issues {
			found = found || i.Code == c.code
		}
		if !found {
			t.Errorf("%s: issues = %+v, want %s", c.name, got.Spans[0].Issues, c.code)
		}
	}
}

func TestCheckClockChange(t *testing.T) {
	dir := NewDirectory()
	dir.AddPerson("user_ann")
	dir.Channels["ok"] = ChannelState{Enabled: true}
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip("no timezone data")
	}
	s := sched(HandoffWeekly, "America/New_York")
	s.DefaultChannelID, s.Steps = "ok", []Step{{Target: TargetOnCall}}
	s.Members = []Member{{UserID: "user_ann"}, {UserID: "user_gone"}}
	from := time.Date(2026, 3, 2, 9, 0, 0, 0, ny)
	got, err := Check(s, dir, from, from.AddDate(0, 0, 21))
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 3, 9, 9, 0, 0, 0, ny)
	if len(got.Spans) != 1 || !got.Spans[0].From.Equal(want) {
		t.Fatalf("spans = %+v, want one from %s", got.Spans, want)
	}
}
