package core

import (
	"context"
	"testing"

	api "github.com/glincker/levelrail/coreapi"
)

func TestClientUsageCounters(t *testing.T) {
	cases := []struct {
		name     string
		services []string
		up       bool
		call     func(c *Client)
		svc      string
		want     ServiceUsage
	}{
		{"not offered falls back", nil, true, func(c *Client) { _, _ = c.Decide(context.Background(), api.EnrollFacts{}) }, "trust", ServiceUsage{FellBack: 1}},
		{"paused trust refused", []string{"Trust"}, false, func(c *Client) { _, _ = c.Decide(context.Background(), api.EnrollFacts{}) }, "trust", ServiceUsage{Refused: 1}},
		{"paused diagnosis falls back", []string{"diagnosis"}, false, func(c *Client) { _, _ = c.Diagnose(context.Background(), api.DiagnoseInput{}) }, "diagnosis", ServiceUsage{FellBack: 1}},
	}
	for _, tc := range cases {
		c := NewClient(nil, tc.services, 0)
		c.SetUp(tc.up)
		tc.call(c)
		got := c.Usage()[tc.svc]
		if got.ServedByEngine != tc.want.ServedByEngine || got.FellBack != tc.want.FellBack || got.Refused != tc.want.Refused || got.LastDecisionAt.IsZero() {
			t.Errorf("%s: got %+v", tc.name, got)
		}
	}
}

func TestUsageEngineCount(t *testing.T) {
	var u usage
	u.note("mesh", OutcomeEngine)
	u.note("mesh", OutcomeEngine)
	if got := u.snapshot()["mesh"]; got.ServedByEngine != 2 {
		t.Errorf("got %+v", got)
	}
}

func TestSupervisorStatusKeepsUsageWhenNotReady(t *testing.T) {
	s := NewSupervisor(Config{}, t.TempDir(), nil)
	s.current = NewClient(nil, []string{"trust"}, 0)
	s.current.stats.note("trust", OutcomeRefused)
	s.set(StateRestarting, "", 1)
	if got := s.Status().Usage["trust"].Refused; got != 1 {
		t.Fatalf("refused = %d, want 1", got)
	}
}
