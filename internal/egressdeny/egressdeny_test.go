package egressdeny

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

const saved = `create levelrail_denied hash:ip,port family inet hashsize 1024 maxelem 1024 counters
add levelrail_denied 203.0.113.9,tcp:443 packets 7 bytes 420
add levelrail_denied 198.51.100.4,udp:123 packets 2 bytes 152
add levelrail_denied 192.0.2.1,icmp:8/0 packets 1 bytes 84
add other_set 10.0.0.1,tcp:80 packets 1 bytes 1
`

func TestParseKeepsOnlyTheDropSet(t *testing.T) {
	got := Parse(strings.NewReader(saved))
	want := []Entry{{"203.0.113.9", 443, "tcp", 7}, {"198.51.100.4", 123, "udp", 2}, {"192.0.2.1", 8, "icmp", 1}}
	if len(got) != len(want) {
		t.Fatalf("entries = %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("entry %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

type fakeRT struct{ out, out6 string }

func (f fakeRT) ListByPrefix(context.Context, string) ([]docker.ContainerState, error) {
	return []docker.ContainerState{
		{ID: "s1", Running: true, Labels: map[string]string{AppLabelKey: "web"}},
		{ID: "x", Running: true},
	}, nil
}

func (f fakeRT) Exec(_ context.Context, _ string, cmd []string) (io.ReadCloser, error) {
	if cmd[len(cmd)-1] == SetName6 {
		return io.NopCloser(strings.NewReader(f.out6)), nil
	}
	return io.NopCloser(strings.NewReader(f.out)), nil
}

type memSink struct {
	seen    map[string]bool
	counts  map[string]int64
	swept   int
	maxRows int
}

func (m *memSink) RecordEgressDenials(_ context.Context, app string, obs []store.EgressDenialObservation, _ time.Time) ([]store.EgressDenialObservation, error) {
	var fresh []store.EgressDenialObservation
	for _, o := range obs {
		k := app + o.Host
		if !m.seen[k] {
			m.seen[k] = true
			fresh = append(fresh, o)
		}
		m.counts[k] += o.Count
	}
	return fresh, nil
}

func (m *memSink) SweepEgressDenials(_ context.Context, _ time.Time, maxRows int) error {
	m.swept++
	m.maxRows = maxRows
	return nil
}

func newCollector(rt Runtime, sink Sink, notified *[]string, clock *time.Time) *Collector {
	return &Collector{
		RT: rt, Sink: sink, Now: func() time.Time { return *clock },
		Settings: Settings{
			RetentionHours: func(context.Context) int { return 24 },
			MaxRows:        func(context.Context) int { return 500 },
			AlertWindow:    func(context.Context) time.Duration { return time.Hour },
			Interval:       func(context.Context) time.Duration { return time.Minute },
		},
		Notify: func(_ context.Context, app string, o store.EgressDenialObservation) {
			*notified = append(*notified, app+"/"+o.Host)
		},
	}
}

func TestCollectCountsDeltasAndAlertsOncePerWindow(t *testing.T) {
	sink := &memSink{seen: map[string]bool{}, counts: map[string]int64{}}
	clock := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	var notified []string
	c := newCollector(fakeRT{out: saved}, sink, &notified, &clock)
	if err := c.Collect(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(notified) != 3 || sink.counts["web203.0.113.9"] != 7 {
		t.Fatalf("first pass notified=%v counts=%v", notified, sink.counts)
	}
	c.RT = fakeRT{out: strings.Replace(saved, "packets 7", "packets 10", 1)}
	clock = clock.Add(time.Minute)
	if err := c.Collect(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(notified) != 3 || sink.counts["web203.0.113.9"] != 10 {
		t.Fatalf("second pass must add only the delta and not re-alert: notified=%v counts=%v", notified, sink.counts)
	}
	if sink.maxRows != 500 || sink.swept != 2 {
		t.Fatalf("retention bound not applied: %+v", sink)
	}
}

func TestShouldAlertReopensAfterWindow(t *testing.T) {
	c := &Collector{}
	now := time.Now()
	if !c.shouldAlert("web", "1.2.3.4", time.Hour, now) || c.shouldAlert("web", "1.2.3.4", time.Hour, now.Add(time.Minute)) {
		t.Fatal("same app and host inside the window must alert once")
	}
	if !c.shouldAlert("api", "1.2.3.4", time.Hour, now) {
		t.Fatal("another app is deduplicated separately")
	}
	if !c.shouldAlert("web", "1.2.3.4", time.Hour, now.Add(2*time.Hour)) {
		t.Fatal("alert did not reopen after the window")
	}
}

func TestZeroRetentionCollectsNothing(t *testing.T) {
	sink := &memSink{seen: map[string]bool{}, counts: map[string]int64{}}
	clock := time.Now()
	var notified []string
	c := newCollector(fakeRT{out: saved}, sink, &notified, &clock)
	c.Settings.RetentionHours = func(context.Context) int { return 0 }
	if err := c.Collect(context.Background()); err != nil || len(sink.counts) != 0 || sink.swept != 0 {
		t.Fatalf("retention 0 stored data: %v %+v", err, sink)
	}
}

func TestParseReadsIPv6Set(t *testing.T) {
	got := Parse(strings.NewReader("add levelrail_denied6 2001:db8::9,tcp:443 packets 3 bytes 180\n"))
	want := Entry{"2001:db8::9", 443, "tcp", 3}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("entries = %+v, want %+v", got, want)
	}
}

func TestCollectIncludesIPv6Drops(t *testing.T) {
	sink := &memSink{seen: map[string]bool{}, counts: map[string]int64{}}
	clock := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	var notified []string
	out6 := "add levelrail_denied6 2001:db8::9,tcp:443 packets 3 bytes 180\n"
	c := newCollector(fakeRT{out: saved, out6: out6}, sink, &notified, &clock)
	if err := c.Collect(context.Background()); err != nil {
		t.Fatal(err)
	}
	if sink.counts["web2001:db8::9"] != 3 || sink.counts["web203.0.113.9"] != 7 {
		t.Fatalf("counts = %v", sink.counts)
	}
}

func TestCollectPrunesCountersOfGoneDestinations(t *testing.T) {
	sink := &memSink{seen: map[string]bool{}, counts: map[string]int64{}}
	clock := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	var notified []string
	c := newCollector(fakeRT{out: saved}, sink, &notified, &clock)
	if err := c.Collect(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(c.last) != 3 {
		t.Fatalf("last = %v", c.last)
	}
	c.RT = fakeRT{out: "add levelrail_denied 203.0.113.9,tcp:443 packets 7 bytes 420\n"}
	if err := c.Collect(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(c.last) != 1 {
		t.Fatalf("stale counters kept: %v", c.last)
	}
}
