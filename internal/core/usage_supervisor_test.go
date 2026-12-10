//go:build !windows

package core

import "testing"

func TestSupervisorStatusKeepsUsageWhenNotReady(t *testing.T) {
	s := NewSupervisor(Config{}, t.TempDir(), nil)
	s.current = NewClient(nil, []string{"trust"}, 0)
	s.current.stats.note("trust", OutcomeRefused)
	s.set(StateRestarting, "", 1)
	if got := s.Status().Usage["trust"].Refused; got != 1 {
		t.Fatalf("refused = %d, want 1", got)
	}
}
