package setupguide

import "testing"

func TestOnboardingStepFollowsTheUsersState(t *testing.T) {
	cases := []struct {
		state string
		want  State
	}{
		{"", ""},
		{"not_started", StateTodo},
		{"in_progress", StateInProgress},
		{"snoozed", StateSkipped},
		{"dismissed", StateSkipped},
		{"completed", StateDone},
	}
	for _, c := range cases {
		g := Derive(Input{Onboarding: c.state, Overrides: map[StepID]string{StepOnboarding: OverrideDone}})
		var got State
		for _, s := range g.Steps {
			if s.ID == StepOnboarding {
				got = s.State
			}
		}
		if got != c.want {
			t.Errorf("onboarding %q: state %q, want %q", c.state, got, c.want)
		}
	}
}
