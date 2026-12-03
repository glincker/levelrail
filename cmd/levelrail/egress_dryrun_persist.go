package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/network"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// egressDryRunSink is the slice of the store the flusher needs.
type egressDryRunSink interface {
	AppendEgressDryRun(ctx context.Context, recs []store.EgressDryRunRecord) error
	SweepEgressDryRun(ctx context.Context, cutoff time.Time, maxRows int) (int64, error)
}

// egressDryRunFlush copies denied-candidate lookups newer than since into the store and sweeps
// expired rows. It returns the new high-water mark. Retention 0 writes nothing and sweeps nothing.
func egressDryRunFlush(ctx context.Context, qlog *network.QueryLog, sink egressDryRunSink, retention time.Duration, maxRows int, since, now time.Time) (time.Time, error) {
	if retention <= 0 {
		return since, nil
	}
	var recs []store.EgressDryRunRecord
	mark := since
	for _, r := range qlog.Query(network.QueryFilter{Since: since}) {
		if r.App == "" || r.QName == "" || !r.Time.After(since) {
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
	if _, err := sink.SweepEgressDryRun(ctx, now.Add(-retention), maxRows); err != nil {
		return mark, err
	}
	return mark, nil
}

// persistEgressDryRunLog flushes the in memory query log into the store every minute while retention is set.
func persistEgressDryRunLog(ctx context.Context, qlog *network.QueryLog, sink egressDryRunSink, settings *runtimesettings.Service, logger *slog.Logger) {
	go func() {
		since := time.Now()
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				retention := time.Duration(settings.Int(ctx, runtimesettings.KeyDNSQueryLogRetention)) * time.Hour
				maxRows := settings.Int(ctx, runtimesettings.KeyDNSEgressLogMaxRows)
				var err error
				if since, err = egressDryRunFlush(ctx, qlog, sink, retention, maxRows, since, time.Now()); err != nil {
					logger.Warn("mesh dns: persist egress dry run log failed", slog.String("error", err.Error()))
				}
			}
		}
	}()
}
