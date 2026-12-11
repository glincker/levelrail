package alerting

import (
	"testing"
	"time"
)

type fakeUPS struct{ on, known bool }

func (f fakeUPS) UPSPower() (bool, bool, string) { return f.on, f.known, "on battery" }

func TestEvaluateUPSOnBattery(t *testing.T) {
	now := time.Now()
	r := Rule{ID: "u", Kind: KindUPSOnBattery}
	fired, _ := EvaluateUPSOnBattery(fakeUPS{on: true, known: true}, r, now)
	if !fired.Firing {
		t.Fatal("on battery must fire")
	}
	lost, _ := EvaluateUPSOnBattery(fakeUPS{}, fired, now)
	if !lost.Firing {
		t.Fatal("an unreadable UPS must not resolve the alert")
	}
}
