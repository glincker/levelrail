package providerpool

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/provision"
)

type fakeManager struct {
	provision.InstanceManager
	rows  []provision.Instance
	err   error
	calls int
}

func (f *fakeManager) ListInstances(context.Context, provision.InstanceScope) ([]provision.Instance, error) {
	f.calls++
	return f.rows, f.err
}

func newTestInventory(fm *fakeManager, links []Link, nodes []NodeAddr, touched *[]string) (*Inventory, *time.Time) {
	clock := time.Unix(1000, 0)
	inv := NewInventory(Sources{
		Resolve: func(context.Context, string) (provision.InstanceManager, error) { return fm, nil },
		Links:   func(context.Context, string) ([]Link, error) { return links, nil },
		Nodes:   func(context.Context) ([]NodeAddr, error) { return nodes, nil },
		Touch: func(_ context.Context, _, machine, _ string, _ time.Time) error {
			*touched = append(*touched, machine)
			return nil
		},
	}, Settings{
		Interval:    func(context.Context) time.Duration { return 5 * time.Minute },
		MinGap:      func(context.Context) time.Duration { return 30 * time.Second },
		CallTimeout: func(context.Context) time.Duration { return time.Second },
	})
	inv.now = func() time.Time { return clock }
	return inv, &clock
}

func TestMatchLinkBeatsIP(t *testing.T) {
	in := provision.Instance{ID: "m1", Name: "vm", PublicIPv4: "203.0.113.5"}
	links := []Link{{NodeID: "n-linked", AccountID: "a1", MachineID: "m1"}}
	nodes := []NodeAddr{{ID: "n-linked", Name: "linked", Address: "10.0.0.1"}, {ID: "n-ip", Name: "byip", Address: "203.0.113.5:8443"}}
	m := Match(in, "a1", links, nodes)
	if m.Node == nil || m.Node.ID != "n-linked" || m.MatchedBy != MatchLink || m.Ambiguous {
		t.Fatalf("Match() = %+v, want link match on n-linked", m)
	}
}

func TestMatchByIPAndAmbiguity(t *testing.T) {
	in := provision.Instance{ID: "m1", PublicIPv4: "203.0.113.5", PublicIPv6: "2001:db8::1"}
	one := []NodeAddr{{ID: "n1", Name: "one", Address: "203.0.113.5:8443"}, {ID: "n2", Name: "two", Address: "198.51.100.1"}}
	if m := Match(in, "a1", nil, one); m.Node == nil || m.Node.ID != "n1" || m.MatchedBy != MatchIP {
		t.Fatalf("single ip match = %+v", m)
	}
	two := append(one, NodeAddr{ID: "n3", Name: "three", Address: "[2001:db8::1]:443"})
	m := Match(in, "a1", nil, two)
	if m.Node != nil || !m.Ambiguous || len(m.Candidates) != 2 {
		t.Fatalf("ambiguous match = %+v, want 2 candidates and no node", m)
	}
}

func TestMatchSkipsNodeLinkedElsewhere(t *testing.T) {
	in := provision.Instance{ID: "m1", PublicIPv4: "203.0.113.5"}
	links := []Link{{NodeID: "n1", AccountID: "a1", MachineID: "m2"}}
	nodes := []NodeAddr{{ID: "n1", Name: "one", Address: "203.0.113.5"}}
	if m := Match(in, "a1", links, nodes); m.Node != nil || m.Ambiguous {
		t.Fatalf("Match() = %+v, want no match for a node linked to another machine", m)
	}
}

func TestInventoryCacheAndMinGap(t *testing.T) {
	fm := &fakeManager{rows: []provision.Instance{{ID: "m1", Name: "b"}, {ID: "m2", Name: "a"}}}
	var touched []string
	inv, clock := newTestInventory(fm, []Link{{NodeID: "n1", AccountID: "a1", MachineID: "m1"}}, []NodeAddr{{ID: "n1", Name: "one"}}, &touched)
	ctx := context.Background()
	snap, err := inv.List(ctx, "a1", false)
	if err != nil || snap.Cached || len(snap.Machines) != 2 || snap.Machines[0].Name != "a" {
		t.Fatalf("first List() = %+v, %v", snap, err)
	}
	if len(touched) != 1 || touched[0] != "m1" {
		t.Fatalf("touched = %v, want only the linked machine", touched)
	}
	if s, _ := inv.List(ctx, "a1", true); !s.Cached || fm.calls != 1 {
		t.Fatalf("refresh inside the gap made a call: calls=%d", fm.calls)
	}
	*clock = clock.Add(time.Minute)
	if s, _ := inv.List(ctx, "a1", true); s.Cached || fm.calls != 2 {
		t.Fatalf("refresh after the gap did not call: calls=%d", fm.calls)
	}
	if _, err := inv.Get(ctx, "a1", "nope", false); !errors.Is(err, ErrMachineNotFound) {
		t.Fatalf("Get(unknown) error = %v", err)
	}
}

func TestInventoryRefresherSkipsFailingAccount(t *testing.T) {
	fm := &fakeManager{err: errors.New("rate limited")}
	var touched []string
	inv, _ := newTestInventory(fm, nil, nil, &touched)
	r := &Refresher{Inv: inv, Accounts: func(context.Context) ([]string, error) { return []string{"a1"}, nil }}
	if n := r.RunOnce(context.Background()); n != 0 {
		t.Fatalf("RunOnce() = %d, want 0 on provider error", n)
	}
	fm.err = nil
	if n := r.RunOnce(context.Background()); n != 1 {
		t.Fatalf("RunOnce() after recovery = %d, want 1", n)
	}
}
