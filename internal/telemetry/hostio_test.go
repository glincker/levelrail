package telemetry

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeIOFixture(t *testing.T, root, name, content string) {
	t.Helper()
	p := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestHostIOSamplerRates(t *testing.T) {
	proc, sys := t.TempDir(), t.TempDir()
	writeIOFixture(t, sys, "block/sda/size", "1")
	writeIOFixture(t, sys, "class/net/eth0/device/x", "")
	writeIOFixture(t, sys, "class/net/eth0/speed", "100\n")
	writeIOFixture(t, sys, "class/net/veth1/statistics/rx_bytes", "999")
	set := func(ios, wait, busy, errs string) {
		writeIOFixture(t, proc, "diskstats", "8 0 sda "+ios+" 0 0 "+wait+" 0 0 0 0 0 "+busy+" 0\n8 1 sda1 900 0 0 900 0 0 0 0 0 900 0\n")
		writeIOFixture(t, sys, "class/net/eth0/statistics/rx_errors", errs)
	}
	s := &HostIOSampler{ProcRoot: proc, SysRoot: sys}
	start := time.Unix(1000, 0)
	set("100", "1000", "0", "0")
	first := s.Sample(start)
	if first.DiskBusyPercent != nil || first.LinkMbps == nil || *first.LinkMbps != 100 {
		t.Fatalf("first reading = %+v", first)
	}
	set("200", "3000", "5000", "20")
	got := s.Sample(start.Add(10 * time.Second))
	for name, c := range map[string]struct {
		got  *float64
		want float64
	}{"busy": {got.DiskBusyPercent, 50}, "latency": {got.DiskLatencyMS, 20}, "errors": {got.NetErrorsPerSec, 2}} {
		if c.got == nil || *c.got != c.want {
			t.Errorf("%s = %v, want %v", name, c.got, c.want)
		}
	}
}
