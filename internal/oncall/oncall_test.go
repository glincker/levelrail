package oncall

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"
)

func sched(handoff, tz string) Schedule {
	return Schedule{ID: "s1", Name: "core", Timezone: tz, Handoff: handoff, HandoffWeekday: 1, HandoffTime: "09:00",
		StartDate: "2026-01-05", Enabled: true,
		Members: []Member{{UserID: "ann"}, {UserID: "bob"}, {UserID: "cy"}}}
}

func TestWhoIsOn(t *testing.T) {
	ny, _ := time.LoadLocation("America/New_York")
	at := func(y int, m time.Month, d, h, mi int, loc *time.Location) time.Time {
		return time.Date(y, m, d, h, mi, 0, 0, loc)
	}
	weekly := sched(HandoffWeekly, "America/New_York")
	withOverride := weekly
	withOverride.Overrides = []Override{{ID: "o1", UserID: "zed", StartsAt: at(2026, 1, 7, 0, 0, time.UTC), EndsAt: at(2026, 1, 8, 0, 0, time.UTC)}}
	cases := []struct {
		name string
		s    Schedule
		t    time.Time
		want string
		over bool
	}{
		{"first slot", weekly, at(2026, 1, 5, 9, 0, ny), "ann", false},
		{"just before handoff stays previous (wraps)", weekly, at(2026, 1, 5, 8, 59, ny), "cy", false},
		{"second week", weekly, at(2026, 1, 12, 9, 0, ny), "bob", false},
		{"midweek", weekly, at(2026, 1, 15, 12, 0, ny), "bob", false},
		{"wraps to first", weekly, at(2026, 1, 26, 9, 0, ny), "ann", false},
		{"timezone: same instant in UTC", weekly, at(2026, 1, 12, 14, 0, time.UTC), "bob", false},
		{"dst week stays on calendar day", weekly, at(2026, 3, 16, 9, 0, ny), "bob", false},
		{"daily", sched(HandoffDaily, "UTC"), at(2026, 1, 7, 9, 0, time.UTC), "cy", false},
		{"daily before handoff", sched(HandoffDaily, "UTC"), at(2026, 1, 7, 8, 0, time.UTC), "bob", false},
		{"override wins", withOverride, at(2026, 1, 7, 12, 0, time.UTC), "zed", true},
		{"override end exclusive", withOverride, at(2026, 1, 8, 0, 0, time.UTC), "ann", false},
	}
	for _, c := range cases {
		got, err := c.s.WhoIsOn(c.t)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got.UserID != c.want || got.Override != c.over {
			t.Errorf("%s: got %s override=%v, want %s override=%v", c.name, got.UserID, got.Override, c.want, c.over)
		}
	}
	if n, _ := weekly.WhoIsOn(at(2026, 1, 5, 9, 0, ny)); n.Next.UserID != "bob" {
		t.Errorf("next = %q, want bob", n.Next.UserID)
	}
	if _, err := (Schedule{Timezone: "UTC"}).WhoIsOn(time.Now()); !errors.Is(err, ErrNoMembers) {
		t.Errorf("empty rotation: %v", err)
	}
}

type fakeStore struct {
	s    []Schedule
	sent map[string]bool
}

func (f *fakeStore) ListSchedules(context.Context) ([]Schedule, error) { return f.s, nil }
func (f *fakeStore) StepSent(_ context.Context, sid, rid string, _ time.Time, step int) (bool, error) {
	return f.sent[sid+rid+strconv.Itoa(step)], nil
}
func (f *fakeStore) MarkStepSent(_ context.Context, sid, rid string, _ time.Time, step int, _ time.Time) error {
	f.sent[sid+rid+strconv.Itoa(step)] = true
	return nil
}

type fakeAlerts struct{ a []Firing }

func (f fakeAlerts) Firing(context.Context) ([]Firing, error) { return f.a, nil }

type fakeAcks struct{ acked map[string]bool }

func (f fakeAcks) Acked(_ context.Context, id string) (bool, error) { return f.acked[id], nil }

type recorder struct{ got []Notice }

func (r *recorder) Notify(_ context.Context, n Notice) error { r.got = append(r.got, n); return nil }

func TestEscalatorCheck(t *testing.T) {
	s := sched(HandoffWeekly, "UTC")
	s.DefaultChannelID = "ch-team"
	s.Steps = []Step{{AfterMinutes: 0, Target: TargetOnCall}, {AfterMinutes: 10, Target: TargetNext}, {AfterMinutes: 30, Target: TargetChannel, ChannelID: "ch-mgr"}}
	since := time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC)
	now := since
	rec := &recorder{}
	acks := fakeAcks{acked: map[string]bool{}}
	e := &Escalator{Store: &fakeStore{s: []Schedule{s}, sent: map[string]bool{}}, Alerts: fakeAlerts{[]Firing{
		{RuleID: "r1", Name: "down", Since: since}, {RuleID: "r2", Name: "acked", Since: since}}},
		Acks: acks, Notifier: rec, Now: func() time.Time { return now }}
	acks.acked["r2"] = true

	check := func(wantTotal int, label string) {
		t.Helper()
		if err := e.Check(context.Background()); err != nil {
			t.Fatal(err)
		}
		if len(rec.got) != wantTotal {
			t.Fatalf("%s: %d notices, want %d", label, len(rec.got), wantTotal)
		}
	}
	check(1, "step 1 at fire time")
	check(1, "no repeat")
	now = since.Add(11 * time.Minute)
	check(2, "step 2")
	if rec.got[1].UserID != "bob" || rec.got[1].Step != 2 {
		t.Errorf("step 2 notice = %+v, want bob", rec.got[1])
	}
	now = since.Add(45 * time.Minute)
	check(3, "step 3")
	check(3, "no repeat after last step")
	if rec.got[2].ChannelID != "ch-mgr" {
		t.Errorf("step 3 channel = %q", rec.got[2].ChannelID)
	}
	if rec.got[0].ChannelID != "ch-team" || rec.got[0].Alert.RuleID != "r1" {
		t.Errorf("step 1 notice = %+v", rec.got[0])
	}
}
