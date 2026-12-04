package alerting

import (
	"context"
	"testing"
	"time"
)

func TestEvaluateLogHazardKeepsStateWhenUnknown(t *testing.T) {
	var notices []string
	known := true
	e := &Engine{}
	e.SetLogHazards(func(context.Context) ([]string, bool) { return notices, known })
	rule := Rule{ID: "r", Kind: KindDockerLogHazard}
	notices = []string{"rule truncates logs"}
	rule, msg := e.evaluateLogHazard(context.Background(), rule, time.Now())
	if !rule.Firing || msg == "" {
		t.Fatalf("firing = %t, msg = %q", rule.Firing, msg)
	}
	notices, known = nil, false
	if rule, _ = e.evaluateLogHazard(context.Background(), rule, time.Now()); !rule.Firing {
		t.Fatal("recovered without being able to look")
	}
	known = true
	if rule, _ = e.evaluateLogHazard(context.Background(), rule, time.Now()); rule.Firing {
		t.Fatal("did not recover")
	}
}
