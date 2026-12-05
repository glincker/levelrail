package main

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/store"
)

// auditChainWatcher verifies the audit chain on a live interval and keeps the newest result
// for the audit_chain_broken alert.
type auditChainWatcher struct {
	db       *store.DB
	interval func(context.Context) time.Duration
	logger   *slog.Logger
	mu       sync.Mutex
	status   alerting.AuditChainStatus
	lastRun  time.Time
}

// AuditChainStatus implements alerting.AuditChainSource.
func (w *auditChainWatcher) AuditChainStatus(context.Context) (alerting.AuditChainStatus, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.status, nil
}

func (w *auditChainWatcher) verify(ctx context.Context, now time.Time) {
	rep, err := w.db.VerifyAuditChain(ctx)
	if err != nil {
		w.logger.Error("audit chain verification failed", slog.String("error", err.Error()))
		return
	}
	st := alerting.AuditChainStatus{Checked: true, OK: rep.ChainOK}
	if rep.FirstBreak != nil {
		st.FirstSeq, st.Reason = rep.FirstBreak.Seq, rep.FirstBreak.Reason
	} else if len(rep.Problems) > 0 {
		st.FirstSeq, st.Reason = rep.Problems[0].Seq, rep.Problems[0].Reason
	}
	w.mu.Lock()
	w.status, w.lastRun = st, now
	w.mu.Unlock()
}

// run re-reads the interval every minute so a settings change applies without a restart.
func (w *auditChainWatcher) run(ctx context.Context) {
	footprint.After(ctx, time.Minute, time.Minute, func(ctx context.Context) {
		now := time.Now()
		every := w.interval(ctx)
		w.mu.Lock()
		due := every > 0 && now.Sub(w.lastRun) >= every
		w.mu.Unlock()
		if due {
			w.verify(ctx, now)
		}
	})
}
