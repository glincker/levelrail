package appsleep

import (
	"testing"

	"github.com/glincker/levelrail/internal/telemetry"
)

func TestUsageFromSamplesScalesAndStaysUnknown(t *testing.T) {
	mem := []telemetry.Sample{{Value: 100}, {Value: 300}}
	got := UsageFromSamples(mem, nil, 2)
	if got.MemoryBytes == nil || *got.MemoryBytes != 400 {
		t.Fatalf("memory = %v, want 400", got.MemoryBytes)
	}
	if got.CPUPercent != nil {
		t.Fatalf("cpu without samples must be unknown, got %v", *got.CPUPercent)
	}
	if u := UsageFromSamples(nil, nil, 1); u.MemoryBytes != nil || u.CPUPercent != nil {
		t.Fatalf("no samples must be unknown, got %+v", u)
	}
}
