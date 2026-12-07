package tunnelpeer

import (
	"context"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var (
	subnet = netip.MustParsePrefix("10.88.0.0/24")
	conn   = netip.MustParseAddr("10.88.0.2")
)

func ask(peer string) bool {
	_, ok := Visitor(context.Background(), peer+":1", []string{"203.0.113.9"})
	return ok
}

func counting(calls *atomic.Int32, gate <-chan struct{}) Lookup {
	return func(context.Context) ([]netip.Addr, error) {
		calls.Add(1)
		if gate != nil {
			<-gate
		}
		return []netip.Addr{conn}, nil
	}
}

func TestOnlyCandidatesAreLookedUpOnce(t *testing.T) {
	t.Cleanup(Disable)
	var calls atomic.Int32
	gate := make(chan struct{})
	Enable(Source{Lookup: counting(&calls, gate), Subnet: subnet, Fingerprint: "a"})
	if ask("172.17.0.5") || ask("198.51.100.4") || calls.Load() != 0 {
		t.Fatalf("a peer outside the subnet caused %d lookups", calls.Load())
	}
	var wg sync.WaitGroup
	var trusted atomic.Int32
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ask("10.88.0.2") {
				trusted.Add(1)
			}
		}()
	}
	// The lock must stay free while the lookup runs.
	if !Enabled() {
		t.Fatal("not enabled")
	}
	time.Sleep(50 * time.Millisecond)
	close(gate)
	wg.Wait()
	if calls.Load() != 1 || trusted.Load() != 8 {
		t.Errorf("lookups=%d trusted=%d, want 1 and 8", calls.Load(), trusted.Load())
	}
}

func TestMaxAgeClampAndInvalidation(t *testing.T) {
	t.Cleanup(Disable)
	t.Setenv(envMaxAge, "24h")
	var calls atomic.Int32
	src := Source{Lookup: counting(&calls, nil), Subnet: subnet, Fingerprint: "a"}
	Enable(src)
	ask("10.88.0.2")
	Enable(src)
	ask("10.88.0.2")
	if calls.Load() != 1 {
		t.Fatalf("unchanged connector: lookups = %d, want 1", calls.Load())
	}
	state.mu.Lock()
	state.checked = time.Now().Add(-maxMaxAge)
	state.mu.Unlock()
	ask("10.88.0.2")
	if calls.Load() != 2 {
		t.Errorf("past the cap: lookups = %d, want 2", calls.Load())
	}
	src.Fingerprint = "b"
	Enable(src)
	ask("10.88.0.2")
	Invalidate()
	ask("10.88.0.2")
	if calls.Load() != 4 {
		t.Errorf("changed or invalidated: lookups = %d, want 4", calls.Load())
	}
}

func TestToggleNotifies(t *testing.T) {
	Disable()
	var n int
	SetOnToggle(func() { n++ })
	t.Cleanup(func() { SetOnToggle(nil); Disable() })
	src := Source{Lookup: counting(new(atomic.Int32), nil), Subnet: subnet}
	Enable(src)
	Enable(src)
	Disable()
	Disable()
	if n != 2 {
		t.Errorf("notifications = %d, want 2", n)
	}
}
