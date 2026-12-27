package fixit

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestBuildQueueResumeFix(t *testing.T) {
	tests := []struct {
		name    string
		hold    BuildQueueHold
		failing bool
	}{
		{"running", BuildQueueHold{State: "running"}, false},
		{"paused recently", BuildQueueHold{State: "paused", Since: time.Now()}, false},
		{"paused too long", BuildQueueHold{Overdue: true, State: "paused", Reason: "builds are paused by dana: disk swap", Since: time.Now().Add(-2 * time.Hour)}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resumedBy := ""
			f := BuildQueueResumeFix(BuildQueueDeps{
				Hold:   func(context.Context) (BuildQueueHold, error) { return tt.hold, nil },
				Resume: func(_ context.Context, actor string) error { resumedBy = actor; return nil },
				Needs:  "write:sensitive",
			})
			a, err := f.Detect(context.Background())
			if err != nil || a.Failing != tt.failing {
				t.Fatalf("Detect = %+v, %v", a, err)
			}
			if tt.failing && !strings.Contains(a.Detail, "paused by dana: disk swap") {
				t.Fatalf("detail = %q, want who and why", a.Detail)
			}
			if !f.NoStanding || f.Needs != "write:sensitive" {
				t.Fatalf("fix = %+v, want no standing run and the resume ability", f)
			}
			if err := f.Run(context.Background(), Input{Actor: "sam"}); err != nil || resumedBy != "sam" {
				t.Fatalf("Run = %v, resumed by %q", err, resumedBy)
			}
		})
	}
}
