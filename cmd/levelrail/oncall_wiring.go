package main

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/oncall"
)

// oncallBridge adapts the alerting engine and database to the small interfaces the on-call escalator uses.
type oncallBridge struct {
	db     *alerting.DB
	engine *alerting.Engine
	mu     sync.Mutex
	rules  map[string]alerting.Rule
}

func (b *oncallBridge) Firing(ctx context.Context) ([]oncall.Firing, error) {
	// ref: 851f7c5b0fc5
	rules, err := b.db.ListEnabledRules(ctx)
	if err != nil {
		return nil, err
	}
	seen := map[string]alerting.Rule{}
	var out []oncall.Firing
	for _, r := range rules {
		if !r.Firing || r.FiringSince == nil {
			continue
		}
		seen[r.ID] = r
		out = append(out, oncall.Firing{RuleID: r.ID, Name: r.Name, App: r.App(), Since: *r.FiringSince})
	}
	b.mu.Lock()
	b.rules = seen
	b.mu.Unlock()
	return out, nil
}

func (b *oncallBridge) Acked(ctx context.Context, ruleID string) (bool, error) {
	return b.db.LatestFiredAcknowledged(ctx, ruleID)
}

func (b *oncallBridge) Notify(ctx context.Context, n oncall.Notice) error {
	b.mu.Lock()
	r, ok := b.rules[n.Alert.RuleID]
	b.mu.Unlock()
	if !ok {
		return fmt.Errorf("oncall: alert %s is no longer firing", n.Alert.RuleID)
	}
	if n.ChannelID == "" {
		return fmt.Errorf("oncall: schedule %q has no channel for step %d", n.Schedule, n.Step)
	}
	label := fmt.Sprintf("[on-call %s, step %d] ", n.Schedule, n.Step)
	if n.UserID != "" {
		label = fmt.Sprintf("[on-call %s, step %d, %s] ", n.Schedule, n.Step, n.UserID)
	}
	return b.engine.NotifyChannel(ctx, n.ChannelID, label, r)
}

func runOnCallEscalation(ctx context.Context, logger *slog.Logger, store oncall.Store, adb *alerting.DB, engine *alerting.Engine, interval func(context.Context) time.Duration) {
	b := &oncallBridge{db: adb, engine: engine}
	esc := &oncall.Escalator{Store: store, Alerts: b, Acks: b, Notifier: b, Now: time.Now}
	startWhenUsed(ctx, logger, "on-call escalation", anyRows(store.ListSchedules), func() {
		go esc.Run(ctx, interval, func(err error) { logger.Warn("on-call escalation check failed", slog.String("error", err.Error())) })
	})
}
