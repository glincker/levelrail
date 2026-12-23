package fixit

import (
	"context"
	"errors"
	"testing"
	"time"
)

type standingStore struct{ attempts []Attempt }

func (s *standingStore) RecentAttempts(context.Context, string, string, int) ([]Attempt, error) {
	return nil, nil
}

func (s *standingStore) CountAttemptsSince(context.Context, string, time.Time) (int, error) {
	return len(s.attempts), nil
}

func (s *standingStore) RecordAttempt(_ context.Context, a Attempt) error {
	s.attempts = append(s.attempts, a)
	return nil
}

func TestApplyStandingGates(t *testing.T) {
	change := func(n int) []Change {
		out := []Change{}
		for range n {
			out = append(out, Change{Label: "x", Bytes: 10})
		}
		return out
	}
	lim := StandingLimits{MaxTargets: 2, MaxBytes: 100}
	for _, tc := range []struct {
		name    string
		risk    Risk
		a       Applicability
		want    error
		applies bool
	}{
		{name: "applies", risk: RiskSafe, a: Applicability{Failing: true, Changes: change(1)}, applies: true},
		{name: "healthy waits", risk: RiskSafe, a: Applicability{Changes: change(1)}, want: ErrStandingWait},
		{name: "empty set", risk: RiskSafe, a: Applicability{Failing: true}, want: ErrStandingRefused},
		{name: "too many", risk: RiskSafe, a: Applicability{Failing: true, Changes: change(3)}, want: ErrStandingRefused},
		{name: "too many counted", risk: RiskSafe, a: Applicability{Failing: true, Changes: change(1), Targets: 9}, want: ErrStandingRefused},
		{name: "needs a choice", risk: RiskSafe, a: Applicability{Failing: true, Changes: change(1), Param: &Param{Name: "p"}}, want: ErrStandingRefused},
		{name: "not safe", risk: RiskRestarts, a: Applicability{Failing: true, Changes: change(1)}, want: ErrStandingRefused},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ran, began := false, false
			e := NewEngine(&standingStore{})
			if err := e.Register(Fix{ID: "f", CheckID: "c", Kind: KindAuto, Risk: tc.risk,
				Detect: func(context.Context) (Applicability, error) { a := tc.a; a.Failing = a.Failing && !ran; return a, nil },
				Run:    func(context.Context, Input) error { ran = true; return nil },
			}); err != nil {
				t.Fatal(err)
			}
			_, err := e.ApplyStanding(context.Background(), "f", "system:fixit", lim, func(View) error { began = true; return nil })
			if !errors.Is(err, tc.want) {
				t.Fatalf("err %v, want %v", err, tc.want)
			}
			if ran != tc.applies || began != tc.applies {
				t.Errorf("ran %v began %v, want %v", ran, began, tc.applies)
			}
		})
	}
}
