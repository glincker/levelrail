package main

import (
	"context"
	"net/netip"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/network"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

type fakeEgressSink struct {
	recs      []store.EgressDryRunRecord
	sweptAt   time.Time
	sweptRows int
}

func (f *fakeEgressSink) AppendEgressDryRun(_ context.Context, r []store.EgressDryRunRecord) error {
	f.recs = append(f.recs, r...)
	return nil
}

func (f *fakeEgressSink) SweepEgressDryRun(_ context.Context, cutoff time.Time, maxRows int) (int64, error) {
	f.sweptAt, f.sweptRows = cutoff, maxRows
	return 0, nil
}

func (f *fakeEgressSink) EgressDryRunMark(context.Context) (time.Time, error) {
	var mark time.Time
	for _, r := range f.recs {
		if r.SeenAt.After(mark) {
			mark = r.SeenAt
		}
	}
	return mark, nil
}

func TestEgressDryRunFlusherResumesFromSavedMark(t *testing.T) {
	ctx := context.Background()
	privacy := network.QueryPrivacyNamesOnly
	log := network.NewQueryLog(network.QueryLogConfig{
		Enabled:  func() bool { return true },
		Size:     func() int { return 100 },
		Privacy:  func() string { return privacy },
		AppForIP: func(netip.Addr) string { return "web" },
	})
	web, t0 := netip.MustParseAddr("172.18.0.5"), time.Now().Add(-time.Hour)
	log.Observe(web, "saved.test.", "A", "REFUSED", network.ReasonRefused, 0, time.Microsecond, t0)
	log.Observe(web, "unsaved.test.", "A", "REFUSED", network.ReasonRefused, 0, time.Microsecond, t0.Add(time.Minute))
	sink := &fakeEgressSink{recs: []store.EgressDryRunRecord{{App: "web", QName: "saved.test.", SeenAt: t0.UTC()}}}
	settings := runtimesettings.New(nil, func(k string) (string, bool) {
		if k == "LEVELRAIL_DNS_QUERY_LOG_RETENTION_HOURS" {
			return "24", true
		}
		return "", false
	})
	f := &egressDryRunFlusher{qlog: log, sink: sink, settings: settings}
	if err := f.Flush(ctx); err != nil || len(sink.recs) != 2 || sink.recs[1].QName != "unsaved.test." {
		t.Fatalf("after restart: %+v, %v", sink.recs, err)
	}
	log.Observe(web, "hidden.test.", "A", "REFUSED", network.ReasonRefused, 0, time.Microsecond, time.Now())
	privacy = network.QueryPrivacyCountersOnly
	if err := f.Flush(ctx); err != nil || len(sink.recs) != 2 {
		t.Fatalf("counters_only saved a name: %+v, %v", sink.recs, err)
	}
}

func TestEgressDryRunFlushOnlyNewAndSweeps(t *testing.T) {
	web := netip.MustParseAddr("172.18.0.5")
	log := network.NewQueryLog(network.QueryLogConfig{
		Enabled:  func() bool { return true },
		Size:     func() int { return 100 },
		Privacy:  func() string { return network.QueryPrivacyNamesOnly },
		AppForIP: func(netip.Addr) string { return "web" },
	})
	t0 := time.Now().Add(-time.Hour)
	log.Observe(web, "a.test.", "A", "REFUSED", network.ReasonRefused, 0, time.Microsecond, t0.Add(time.Minute))
	log.Observe(web, "b.test.", "A", "REFUSED", network.ReasonRefused, 0, time.Microsecond, t0.Add(2*time.Minute))
	sink := &fakeEgressSink{}
	now := time.Now()

	mark, err := egressDryRunFlush(context.Background(), log, sink, 24*time.Hour, 500, t0, now)
	if err != nil || len(sink.recs) != 2 {
		t.Fatalf("first flush: %d records, %v", len(sink.recs), err)
	}
	if sink.sweptRows != 500 || sink.sweptAt.After(now.Add(-23*time.Hour)) {
		t.Fatalf("sweep args %v %d", sink.sweptAt, sink.sweptRows)
	}
	if _, err := egressDryRunFlush(context.Background(), log, sink, 24*time.Hour, 500, mark, now); err != nil || len(sink.recs) != 2 {
		t.Fatalf("second flush must add nothing, got %d, %v", len(sink.recs), err)
	}
	off := &fakeEgressSink{}
	if _, err := egressDryRunFlush(context.Background(), log, off, 0, 500, t0, now); err != nil || len(off.recs) != 0 || !off.sweptAt.IsZero() {
		t.Fatalf("retention 0 must be inert")
	}
}
