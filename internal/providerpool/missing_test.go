package providerpool

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/provision"
)

type markLog struct {
	since map[string]*time.Time
	state map[string]string
}

func newMarkLog() *markLog {
	return &markLog{since: map[string]*time.Time{}, state: map[string]string{}}
}

func (m *markLog) mark(_ context.Context, node string, since *time.Time, state string) error {
	m.since[node], m.state[node] = since, state
	return nil
}

func TestMissingNeedsConsecutiveSuccessfulListings(t *testing.T) {
	log := newMarkLog()
	tr := &Tracker{After: func(context.Context) int { return 3 }, Mark: log.mark}
	links := []Link{{NodeID: "n1", AccountID: "a1", MachineID: "m1"}}
	at := time.Unix(100, 0)
	for i := 0; i < 2; i++ {
		tr.Observe(context.Background(), "a1", nil, links, at)
	}
	if log.since["n1"] != nil {
		t.Fatal("marked before the threshold")
	}
	// Seen again: the count restarts.
	tr.Observe(context.Background(), "a1", []Machine{{ID: "m1", State: "running"}}, links, at)
	tr.Observe(context.Background(), "a1", nil, links, at)
	tr.Observe(context.Background(), "a1", nil, links, at)
	if log.since["n1"] != nil {
		t.Fatal("count did not restart after a sighting")
	}
	tr.Observe(context.Background(), "a1", nil, links, at)
	if log.since["n1"] == nil || log.state["n1"] != WarnMissing {
		t.Fatalf("not marked after 3 misses: %v %q", log.since["n1"], log.state["n1"])
	}
}

func TestMissingFailedListingNeverCounts(t *testing.T) {
	fm := &fakeManager{err: errors.New("provider down")}
	log := newMarkLog()
	tr := &Tracker{After: func(context.Context) int { return 1 }, Mark: log.mark}
	links := []Link{{NodeID: "n1", AccountID: "a1", MachineID: "m1"}}
	var touched []string
	inv, clock := newTestInventory(fm, links, nil, &touched)
	inv.src.Missing = tr
	for i := 0; i < 3; i++ {
		*clock = clock.Add(time.Hour)
		if _, err := inv.List(context.Background(), "a1", true); err == nil {
			t.Fatal("want the listing error")
		}
	}
	if len(log.since) != 0 {
		t.Fatalf("failed listings marked nodes: %v", log.since)
	}
	fm.err, fm.rows = nil, nil
	*clock = clock.Add(time.Hour)
	if _, err := inv.List(context.Background(), "a1", true); err != nil {
		t.Fatal(err)
	}
	if log.since["n1"] == nil {
		t.Fatal("a good empty listing should count")
	}
}

func TestMissingGoneStatesMarkAtOnceAndKeepMark(t *testing.T) {
	log := newMarkLog()
	tr := &Tracker{After: func(context.Context) int { return 9 }, Mark: log.mark}
	links := []Link{{NodeID: "n1", AccountID: "a1", MachineID: "m1"}, {NodeID: "n2", AccountID: "a1", MachineID: "m2"}}
	ms := []Machine{
		{ID: "m1", State: string(provision.InstanceStateTerminating), RawState: "destroying"},
		{ID: "m2", State: string(provision.InstanceStateStopped), RawState: "suspended"},
	}
	tr.Observe(context.Background(), "a1", ms, links, time.Unix(5, 0))
	if log.state["n1"] != WarnDestroying || log.state["n2"] != WarnSuspended || log.since["n1"] == nil {
		t.Fatalf("marks = %v", log.state)
	}
	var touched []string
	inv, _ := newTestInventory(&fakeManager{rows: []provision.Instance{{ID: "m1", State: provision.InstanceStateTerminating, RawState: "destroying"}}},
		[]Link{{NodeID: "n1", AccountID: "a1", MachineID: "m1"}}, []NodeAddr{{ID: "n1", Name: "one"}}, &touched)
	if _, err := inv.List(context.Background(), "a1", true); err != nil {
		t.Fatal(err)
	}
	if len(touched) != 0 {
		t.Fatalf("a leaving machine was touched, which would clear its mark: %v", touched)
	}
}

func TestMissingClearsWhenMachineReturns(t *testing.T) {
	log := newMarkLog()
	since := time.Unix(1, 0)
	log.since["n1"], log.state["n1"] = &since, WarnMissing
	tr := &Tracker{Mark: log.mark}
	links := []Link{{NodeID: "n1", AccountID: "a1", MachineID: "m1", MissingSince: &since}}
	tr.Observe(context.Background(), "a1", []Machine{{ID: "m1", State: "running", RawState: "running"}}, links, time.Unix(9, 0))
	if log.since["n1"] != nil {
		t.Fatal("mark not cleared")
	}
}

func TestMissingSkipsIneligibleAccountAndWarningCodes(t *testing.T) {
	log := newMarkLog()
	tr := &Tracker{After: func(context.Context) int { return 1 }, Mark: log.mark,
		Eligible: func(context.Context, string) bool { return false }}
	tr.Observe(context.Background(), "a1", nil, []Link{{NodeID: "n1", AccountID: "a1", MachineID: "m1"}}, time.Now())
	if len(log.since) != 0 {
		t.Fatal("ineligible account was tracked")
	}
	if Warning("running", false) != "" || Warning("running", true) != WarnMissing || Warning(WarnSuspended, false) != WarnSuspended {
		t.Fatal("warning codes wrong")
	}
}
