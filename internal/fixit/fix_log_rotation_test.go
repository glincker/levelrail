package fixit

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestLogRotationFixPlanAndRun(t *testing.T) {
	t.Parallel()
	plan := LogLimitPlan{
		Files: 4, PendingDefaults: true,
		Apps: []LogLimitApp{{Name: "api", Containers: []string{"api-1"}}, {Name: "locked", Blocked: "app is protected"},
			{Name: "web", Containers: []string{"web-1"}}, {Name: "worker", Containers: []string{"worker-1"}}},
		Left: []LogLimitContainer{{Name: "db", Reason: "database"}},
	}
	var restarted []string
	var saved [2]int
	f := LogRotationFix(LogLimitDeps{
		Plan:      func(context.Context) (LogLimitPlan, error) { return plan, nil },
		SetLimits: func(_ context.Context, s, n int, _ string) error { saved = [2]int{s, n}; return nil },
		Restart: func(_ context.Context, app, _ string) error {
			if app == "web" {
				return errors.New("unhealthy")
			}
			restarted = append(restarted, app)
			return nil
		},
	})
	a, err := f.Detect(context.Background())
	if err != nil || !a.Failing || a.Targets != 3 || a.Param.Default != ":4" || f.StandingEligible() || f.Reversible {
		t.Fatalf("detect: %+v %v", a, err)
	}
	if !strings.Contains(fmt.Sprint(a.Changes), "not on a volume are lost") {
		t.Fatalf("preview must warn about lost files: %+v", a.Changes)
	}
	for _, params := range []map[string]string{nil, {"rotation.old": "10:4"}, {plan.ParamName(): "10:9"}, {plan.ParamName(): "0:4"}} {
		if err := f.Run(context.Background(), Input{Params: params}); err == nil || saved != [2]int{} || restarted != nil {
			t.Fatalf("%v must be refused: %v %v %v", params, err, saved, restarted)
		}
	}
	err = f.Run(context.Background(), Input{Params: map[string]string{plan.ParamName(): "10:"}})
	if err == nil || saved != [2]int{10, 4} || len(restarted) != 1 || !strings.Contains(err.Error(), "not restarted: worker") {
		t.Fatalf("run: %v %v %v", err, saved, restarted)
	}
}
