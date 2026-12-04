package api

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/hostlogs"
	"github.com/glincker/levelrail/internal/telemetry"
)

func TestDoctorDockerLogChecks(t *testing.T) {
	if got := hostLogCheck("c", "n", hostlogs.Finding{}); got.Status != doctorStatusUnknown {
		t.Fatalf("unknown probe = %q", got.Status)
	}
	now := time.Now()
	at := func(minutes int, v float64) telemetry.Sample {
		return telemetry.Sample{Timestamp: now.Add(-time.Duration(minutes) * time.Minute), Value: v}
	}
	if _, ok := sustainedOver([]telemetry.Sample{at(2, 99), at(1, 99)}, 50, 10*time.Minute, now); ok {
		t.Fatal("a short history must be unknown")
	}
	if busy, ok := sustainedOver([]telemetry.Sample{at(9, 99), at(1, 99)}, 50, 10*time.Minute, now); !ok || !busy {
		t.Fatal("sustained load not reported")
	}
	if busy, ok := sustainedOver([]telemetry.Sample{at(9, 1), at(1, 99)}, 50, 10*time.Minute, now); !ok || busy {
		t.Fatal("a spike reported as sustained")
	}
}
