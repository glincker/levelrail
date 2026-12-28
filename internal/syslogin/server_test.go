package syslogin

import (
	"bufio"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/telemetry"
)

func TestAcceptFiltersSourceAndRate(t *testing.T) {
	s := &Server{queue: make(chan telemetry.LogEntry, 10)}
	cfg := Config{Allowed: ParseAllowed("192.168.1.0/24, junk"), PerSecond: 1}
	now := time.Unix(100, 0)
	s.Accept(cfg, netip.MustParseAddr("10.0.0.1"), "<11>nope", now)
	s.Accept(cfg, netip.MustParseAddr("::ffff:192.168.1.5"), "<11>link down", now)
	s.Accept(cfg, netip.MustParseAddr("192.168.1.5"), "<14>second", now)
	got := s.Snapshot()
	if got.Received != 1 || got.DroppedSource != 1 || got.DroppedRate != 1 {
		t.Fatalf("status = %+v", got)
	}
	e := <-s.queue
	if e.Message != "error: link down" || e.Stream != "stderr" || e.ContainerID != "192.168.1.5" {
		t.Fatalf("entry = %+v", e)
	}
}

func TestReadFrame(t *testing.T) {
	r := bufio.NewReader(strings.NewReader("5 <1>ab<2>cd\n<3>ef"))
	for _, want := range []string{"<1>ab", "<2>cd\n", "<3>ef"} {
		got, err := readFrame(r)
		if err != nil || got != want {
			t.Fatalf("frame = %q %v, want %q", got, err, want)
		}
	}
}
