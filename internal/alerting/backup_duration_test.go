package alerting

import (
	"context"
	"testing"
	"time"
)

type fakeBackupDurations []int64

func (f fakeBackupDurations) RecentBackupDurations(context.Context) ([]BackupDurationSeries, error) {
	return []BackupDurationSeries{{Resource: "main", Seconds: f}}, nil
}

func TestEvaluateBackupDuration(t *testing.T) {
	policy := BackupDurationPolicy{Percent: 100, Baseline: 3, MinSeconds: 60}
	tests := []struct {
		name string
		in   fakeBackupDurations
		want bool
	}{
		{"slower than ratio", fakeBackupDurations{500, 100, 110, 90}, true},
		{"within ratio", fakeBackupDurations{190, 100, 100, 100}, false},
		{"not enough history", fakeBackupDurations{500, 100, 100}, false},
		{"under the floor", fakeBackupDurations{30, 5, 5, 5}, false},
	}
	for _, tt := range tests {
		got, _, err := EvaluateBackupDuration(context.Background(), tt.in, policy, Rule{ID: "r", Kind: KindBackupDuration}, time.Now())
		if err != nil || got.Firing != tt.want {
			t.Errorf("%s: firing=%v err=%v", tt.name, got.Firing, err)
		}
	}
}
