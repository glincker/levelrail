package alerting

import (
	"context"
	"testing"
	"time"
)

func TestCertServedEvaluate(t *testing.T) {
	ctx, now := context.Background(), time.Now()
	h := &CertServedHealth{}
	firing := Rule{ID: "s", Kind: KindCertServedMismatch, Firing: true}
	if got, _, _, err := EvaluateCertServed(ctx, h, firing, now); err != nil || !got.Firing {
		t.Fatalf("before first cycle: firing=%v err=%v", got.Firing, err)
	}
	h.Set([]CertServedFinding{{Host: "a.example.org", Status: "mismatch", Detail: "wrong certificate"}})
	got, notice, hosts, err := EvaluateCertServed(ctx, h, Rule{ID: "s"}, now)
	if err != nil || !got.Firing || notice == "" || len(hosts) != 1 {
		t.Fatalf("mismatch: %+v %q %v %v", got, notice, hosts, err)
	}
	h.Set(nil)
	if got, _, _, err = EvaluateCertServed(ctx, h, got, now); err != nil || got.Firing {
		t.Fatalf("recovery: firing=%v err=%v", got.Firing, err)
	}
}
