package builtin

import (
	"context"
	"testing"

	api "github.com/glincker/levelrail/coreapi"
)

func TestScorePostureWeighsSeverity(t *testing.T) {
	cases := []struct {
		name string
		in   []api.PostureFinding
		want int
	}{
		{"clean", nil, 100},
		{"info costs nothing", []api.PostureFinding{{ID: "a", Severity: "info"}}, 100},
		{"warn and critical", []api.PostureFinding{{ID: "a", Severity: "warn"}, {ID: "b", Severity: "critical"}}, 45},
		{"floors at zero", []api.PostureFinding{{Severity: "critical"}, {Severity: "critical"}, {Severity: "critical"}}, 0},
	}
	for _, c := range cases {
		got, err := New().Posture.ScorePosture(context.Background(), api.PostureFacts{Findings: c.in})
		if err != nil || got != c.want {
			t.Errorf("%s: got %d, %v want %d", c.name, got, err, c.want)
		}
	}
}
