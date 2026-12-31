package alerting

import (
	"context"
	"strings"
	"testing"
	"time"
)

type fakeReplicaLags []ReplicaLag

func (f fakeReplicaLags) ReplicaLags(context.Context) ([]ReplicaLag, error) { return f, nil }

func TestEvaluateReplicaLagFiresAndResolves(t *testing.T) {
	now := time.Now()
	high, low := int64(900), int64(2)
	r := Rule{ID: "r1", Kind: KindReplicaLag}

	fired, notice, err := EvaluateReplicaLag(context.Background(), fakeReplicaLags{{Database: "main", NodeID: "n2", LagSeconds: &high}}, 300, r, now)
	if err != nil || !fired.Firing || !strings.Contains(notice, "main") {
		t.Fatalf("firing=%v notice=%q err=%v", fired.Firing, notice, err)
	}
	for name, src := range map[string]fakeReplicaLags{
		"caught up": {{Database: "main", LagSeconds: &low}},
		"unknown":   {{Database: "main"}},
	} {
		got, _, err := EvaluateReplicaLag(context.Background(), src, 300, fired, now)
		if err != nil || got.Firing {
			t.Errorf("%s: firing=%v err=%v", name, got.Firing, err)
		}
	}
	off, _, _ := EvaluateReplicaLag(context.Background(), fakeReplicaLags{{LagSeconds: &high}}, 0, fired, now)
	if off.Firing {
		t.Error("a zero limit must turn the check off")
	}
}
