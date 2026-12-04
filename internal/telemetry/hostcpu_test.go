package telemetry

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

func writeProc(t *testing.T, root, rel, body string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestCPUSamplerBusyAndSteal(t *testing.T) {
	root := t.TempDir()
	writeProc(t, root, "stat", "cpu  100 0 100 700 0 0 0 100 0 0\ncpu0 1\ncpu1 1\n")
	s := &CPUSampler{Root: root}
	first := s.Sample()
	if first.BusyPercent != nil || first.StealPercent != nil {
		t.Fatalf("first sample must be unknown, got %+v", first)
	}
	writeProc(t, root, "stat", "cpu  150 0 150 750 50 0 0 200 0 0\ncpu0 1\ncpu1 1\n")
	got := s.Sample()
	if got.BusyPercent == nil || got.StealPercent == nil {
		t.Fatalf("want known values, got %+v", got)
	}
	if math.Abs(*got.BusyPercent-33.333) > 0.01 || math.Abs(*got.StealPercent-33.333) > 0.01 {
		t.Fatalf("busy %v steal %v", *got.BusyPercent, *got.StealPercent)
	}
}

func TestCPUSamplerUnknownNeverZero(t *testing.T) {
	root := t.TempDir()
	s := &CPUSampler{Root: root}
	if got := s.Sample(); got.BusyPercent != nil || got.StealPercent != nil {
		t.Fatalf("missing proc must be unknown, got %+v", got)
	}
	writeProc(t, root, "stat", "cpu  100 0 100 700\n")
	s.Sample()
	writeProc(t, root, "stat", "cpu  200 0 100 800\n")
	got := s.Sample()
	if got.BusyPercent == nil || got.StealPercent != nil {
		t.Fatalf("short line: busy known, steal unknown, got %+v", got)
	}
	writeProc(t, root, "stat", "cpu  1 0 1 1\n")
	if got := s.Sample(); got.BusyPercent != nil {
		t.Fatalf("counter reset must be unknown, got %v", *got.BusyPercent)
	}
}

func TestProcessCPUSampler(t *testing.T) {
	root := t.TempDir()
	stat := func(total, ticks string) {
		writeProc(t, root, "stat", "cpu  "+total+" 0 0 0 0 0 0 0\ncpu0 1\ncpu1 1\n")
		writeProc(t, root, "42/comm", "dockerd\n")
		writeProc(t, root, "42/stat", "42 (dockerd) S 1 1 1 0 -1 0 0 0 0 0 "+ticks+" 0 0 0 20 0 1 0 5 0\n")
	}
	s := &ProcessCPUSampler{Root: root, Name: "dockerd"}
	stat("1000", "100")
	if got := s.Sample(); got != nil {
		t.Fatalf("first sample must be unknown, got %v", *got)
	}
	stat("1200", "150")
	got := s.Sample()
	if got == nil || math.Abs(*got-50) > 0.01 {
		t.Fatalf("want 50 percent of one core, got %v", got)
	}
	absent := &ProcessCPUSampler{Root: root, Name: "nothere"}
	if absent.Sample() != nil {
		t.Fatal("absent process must be unknown")
	}
}
