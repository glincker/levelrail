package agent

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
)

type fakeEngineRuntime struct {
	docker.Runtime
	res   docker.EngineResources
	err   error
	calls int
}

func (f *fakeEngineRuntime) EngineResources(context.Context) (docker.EngineResources, error) {
	f.calls++
	return f.res, f.err
}

type plainRuntime struct{ docker.Runtime }

func TestApplyEngineCapacity(t *testing.T) {
	host := HostReport{MemoryTotalBytes: 32 << 30, MemoryAvailableBytes: 20 << 30, CPUCores: 16}
	engineErr := errors.New("engine down")
	tests := []struct {
		name    string
		goos    string
		rt      docker.Runtime
		want    HostReport
		wantErr error
	}{
		{"linux keeps host totals", "linux", &fakeEngineRuntime{res: docker.EngineResources{MemoryTotalBytes: 8 << 30, CPUs: 4}}, host, nil},
		{"darwin keeps host totals", "darwin", &fakeEngineRuntime{res: docker.EngineResources{MemoryTotalBytes: 8 << 30, CPUs: 4}}, host, nil},
		{"windows uses engine totals and clamps available", "windows", &fakeEngineRuntime{res: docker.EngineResources{MemoryTotalBytes: 8 << 30, CPUs: 4}},
			HostReport{MemoryTotalBytes: 8 << 30, MemoryAvailableBytes: 8 << 30, CPUCores: 4}, nil},
		{"windows keeps host available under engine total", "windows", &fakeEngineRuntime{res: docker.EngineResources{MemoryTotalBytes: 30 << 30, CPUs: 8}},
			HostReport{MemoryTotalBytes: 30 << 30, MemoryAvailableBytes: 20 << 30, CPUCores: 8}, nil},
		{"windows engine error keeps host totals", "windows", &fakeEngineRuntime{err: engineErr}, host, engineErr},
		{"windows runtime without info keeps host totals", "windows", plainRuntime{}, host, errNoEngineResources},
		{"windows empty info keeps host totals", "windows", &fakeEngineRuntime{}, host, errNoEngineResources},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := host
			err := applyEngineCapacity(context.Background(), tt.goos, tt.rt, &got)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if got.MemoryTotalBytes != tt.want.MemoryTotalBytes || got.MemoryAvailableBytes != tt.want.MemoryAvailableBytes || got.CPUCores != tt.want.CPUCores {
				t.Fatalf("report = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestHostProbeWarnsOnceWhenEngineUnreadable(t *testing.T) {
	tests := []struct {
		name      string
		goos      string
		wantWarns int
	}{
		{"windows warns once", "windows", 1},
		{"linux never asks the engine", "linux", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			rt := &fakeEngineRuntime{err: errors.New("engine down")}
			probe := newHostProbe(rt, t.TempDir(), tt.goos, slog.New(slog.NewTextHandler(&buf, nil)))
			probe(context.Background())
			probe(context.Background())
			if got := strings.Count(buf.String(), "engine memory and cpu unreadable"); got != tt.wantWarns {
				t.Fatalf("warnings = %d, want %d: %s", got, tt.wantWarns, buf.String())
			}
			if tt.goos != "windows" && rt.calls != 0 {
				t.Fatalf("engine called %d times on %s", rt.calls, tt.goos)
			}
		})
	}
}
