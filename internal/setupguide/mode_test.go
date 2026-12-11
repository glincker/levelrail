package setupguide

import (
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

func TestDeriveByMode(t *testing.T) {
	ids := func(g Guide) (out []StepID) {
		for _, s := range g.Steps {
			out = append(out, s.ID)
		}
		return out
	}
	base := ids(Derive(Input{}))
	for _, tc := range []struct {
		mode   string
		first  StepID
		hidden bool
	}{
		{"", StepFirstApp, false},
		{"vps-multi", StepFirstApp, false},
		{runtimesettings.ModeHybrid, StepFirstApp, false},
		{runtimesettings.ModeServer, StepFirstApp, false},
		{runtimesettings.ModeHome, StepFirstApp, false},
		{runtimesettings.ModeComputer, StepFirstApp, true},
		{"laptop", StepFirstApp, true},
	} {
		g := Derive(Input{Mode: tc.mode})
		got := ids(g)
		if got[0] != tc.first {
			t.Errorf("%q: first step %q, want %q", tc.mode, got[0], tc.first)
		}
		if runtimesettings.NormalizeUsageMode(tc.mode) == runtimesettings.ModeHybrid && !slices.Equal(got, base) {
			t.Errorf("%q: order differs from the default", tc.mode)
		}
		sorted, want := slices.Clone(got), slices.Clone(base)
		slices.Sort(sorted)
		slices.Sort(want)
		if !slices.Equal(sorted, want) {
			t.Errorf("%q: steps changed, not just reordered", tc.mode)
		}
		for _, s := range g.Steps {
			if s.ID == StepTLS && (s.State == StateNotApplicable) != tc.hidden {
				t.Errorf("%q: tls state %q", tc.mode, s.State)
			}
		}
	}
}
