package main

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/network"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// egressDryRunSink is the slice of the store the flusher needs.
type egressDryRunSink interface {
	AppendEgressDryRun(ctx context.Context, recs []store.EgressDryRunRecord) error
	SweepEgressDryRun(ctx context.Context, cutoff time.Time, maxRows int) (int64, error)
	EgressDryRunMark(ctx context.Context) (time.Time, error)
}

// egressDryRunFlush copies app lookups newer than since into the store and sweeps expired rows.
// It returns the new high-water mark. Retention 0 writes nothing and sweeps nothing.
func egressDryRunFlush(ctx context.Context, qlog *network.QueryLog, sink egressDryRunSink, retention time.Duration, maxRows int, since, now time.Time) (time.Time, error) {
	if retention <= 0 {
		return since, nil
	}
	var recs []store.EgressDryRunRecord
	mark := since
	cutoff := now.Add(-retention)
	var pending []network.QueryRecord
	// counters_only stores no names, including ones still in the ring from before the switch.
	if qlog.Privacy() != network.QueryPrivacyCountersOnly {
		pending = qlog.Query(network.QueryFilter{Since: since})
	}
	for _, r := range pending {
		if r.App == "" || r.QName == "" || !r.Time.After(since) || r.Time.Before(cutoff) {
			continue
		}
		recs = append(recs, store.EgressDryRunRecord{App: r.App, QName: r.QName, Reason: r.Reason, SeenAt: r.Time})
		if r.Time.After(mark) {
			mark = r.Time
		}
	}
	if err := sink.AppendEgressDryRun(ctx, recs); err != nil {
		return since, err
	}
	if _, err := sink.SweepEgressDryRun(ctx, cutoff, maxRows); err != nil {
		return mark, err
	}
	return mark, nil
}

// egressDryRunFlusher serializes the periodic, on read and shutdown flushes.
type egressDryRunFlusher struct {
	qlog     *network.QueryLog
	sink     egressDryRunSink
	settings *runtimesettings.Service

	mu     sync.Mutex
	since  time.Time
	loaded bool
}

// Flush saves pending lookups. It resumes from the newest saved one, so lookups restored
// from the query log file are neither lost nor counted twice after a restart.
func (f *egressDryRunFlusher) Flush(ctx context.Context) error {
	retention := time.Duration(f.settings.Int(ctx, runtimesettings.KeyDNSQueryLogRetention)) * time.Hour
	if retention <= 0 {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.loaded {
		mark, err := f.sink.EgressDryRunMark(ctx)
		if err != nil {
			return err
		}
		f.since, f.loaded = mark, true
	}
	maxRows := f.settings.Int(ctx, runtimesettings.KeyDNSEgressLogMaxRows)
	var err error
	f.since, err = egressDryRunFlush(ctx, f.qlog, f.sink, retention, maxRows, f.since, time.Now())
	return err
}

// persistEgressDryRunLog flushes the in memory query log into the store every minute while retention is set.
func persistEgressDryRunLog(ctx context.Context, qlog *network.QueryLog, sink egressDryRunSink, settings *runtimesettings.Service, logger *slog.Logger) *egressDryRunFlusher {
	f := &egressDryRunFlusher{qlog: qlog, sink: sink, settings: settings}
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if err := f.Flush(ctx); err != nil {
					logger.Warn("mesh dns: persist egress dry run log failed", slog.String("error", err.Error()))
				}
			}
		}
	}()
	return f
}
