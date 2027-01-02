package willitfit

import (
	"testing"

	"github.com/glincker/levelrail/internal/placement"
)

func TestCheck(t *testing.T) {
	const gib = int64(1 << 30)
	server := Server{
		CPUMilli: placement.Measured(4000), UsedCPUMilli: placement.Measured(500),
		MemoryBytes: placement.Measured(10 * gib), UsedMemoryBytes: placement.Measured(2 * gib),
		CommittedMemoryBytes: 4 * gib,
	}
	noUsage := server
	noUsage.UsedMemoryBytes = placement.Amount{}
	mem := func(n int64) Service { return Service{Name: "web", MemoryLimitBytes: n * gib, CPULimitMilli: 500} }

	tests := []struct {
		name     string
		server   Server
		services []Service
		want     string
	}{
		{"fits", server, []Service{mem(1)}, Fits},
		{"tight on committed limits", server, []Service{mem(5)}, Tight},
		{"over memory", server, []Service{mem(7)}, DoesNotFit},
		{"replicas multiply", server, []Service{{Name: "w", Replicas: 4, MemoryLimitBytes: 2 * gib}}, DoesNotFit},
		{"nothing declared or measured", server, []Service{mem(1), {Name: "db"}}, Unknown},
		{"measured stands in", server, []Service{{Name: "db", MeasuredMemoryBytes: gib, MeasuredCPUMilli: 100}}, Fits},
		{"no cpu figure is not fatal", server, []Service{{Name: "w", MemoryLimitBytes: gib}}, Fits},
		{"known overflow beats unknown", server, []Service{mem(7), {Name: "db"}}, DoesNotFit},
		{"usage unmeasured", noUsage, []Service{mem(1)}, Unknown},
		{"cpu oversubscribed is tight", server, []Service{{Name: "w", Replicas: 4, CPULimitMilli: 1000, MemoryLimitBytes: gib / 4}}, Tight},
		{"cpu limit above host", server, []Service{{Name: "w", CPULimitMilli: 8000, MemoryLimitBytes: gib}}, DoesNotFit},
		{"no capacity", Server{}, []Service{mem(1)}, Unknown},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Check(tc.server, tc.services, DefaultThresholds())
			if got.Verdict != tc.want {
				t.Fatalf("verdict = %s, want %s (memory: %s, cpu: %s)", got.Verdict, tc.want, got.Memory.Message, got.CPU.Message)
			}
		})
	}
}

func TestFromEnv(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		want    Thresholds
		wantErr bool
	}{
		{"defaults", nil, DefaultThresholds(), false},
		{"overrides", map[string]string{EnvTightPercent: "70", EnvMaxPercent: "120"}, Thresholds{70, 120}, false},
		{"not a number", map[string]string{EnvMaxPercent: "lots"}, Thresholds{}, true},
		{"tight above max", map[string]string{EnvTightPercent: "101"}, Thresholds{}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := FromEnv(func(k string) (string, bool) { v, ok := tc.env[k]; return v, ok })
			if got != tc.want || (err != nil) != tc.wantErr {
				t.Fatalf("FromEnv = %+v, %v", got, err)
			}
		})
	}
}
