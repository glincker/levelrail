package appkeys

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// UsageStore persists the meter's counts.
type UsageStore interface {
	RecordDomainAPIKeyUsage(ctx context.Context, usage []store.DomainAPIKeyUsage, lastUsed map[string]time.Time) error
	ListDomainAPIKeyUsageForDay(ctx context.Context, day string) ([]store.DomainAPIKeyUsage, error)
	PruneDomainAPIKeyUsage(ctx context.Context, beforeDay string) error
}

// Load reads today's stored counts once a day, so a restart does not reset
// daily quotas. The read runs without the lock, so a slow store holds up only the
// requests that need the new day.
func (m *Meter) Load(ctx context.Context, s UsageStore, now time.Time) error {
	day := Day(now)
	m.mu.Lock()
	loaded := m.seeded >= day
	m.mu.Unlock()
	if loaded {
		return nil
	}
	rows, err := s.ListDomainAPIKeyUsageForDay(ctx, day)
	if err != nil {
		return fmt.Errorf("appkeys: load usage: %w", err)
	}
	seed := make(map[string]int64, len(rows))
	for _, r := range rows {
		seed[r.KeyID] = r.Allowed
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.seeded >= day {
		return nil
	}
	m.seeded, m.seed = day, seed
	for id, s := range m.states {
		// After a minute the rate allowance is full again, so nothing is lost with the state.
		if s.day < day && now.Sub(s.refilled) >= time.Minute {
			delete(m.states, id)
		}
	}
	return nil
}

// Flush writes the collected counts. A failed write keeps them for the next one.
func (m *Meter) Flush(ctx context.Context, s UsageStore) error {
	m.mu.Lock()
	pending, lastUsed := m.pending, m.lastUsed
	m.pending, m.lastUsed = map[usageKey]*store.DomainAPIKeyUsage{}, map[string]time.Time{}
	m.mu.Unlock()
	usage := make([]store.DomainAPIKeyUsage, 0, len(pending))
	for _, u := range pending {
		usage = append(usage, *u)
	}
	err := s.RecordDomainAPIKeyUsage(ctx, usage, lastUsed)
	if err == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, u := range pending {
		if cur := m.pending[k]; cur != nil {
			cur.Allowed += u.Allowed
			cur.Limited += u.Limited
		} else {
			m.pending[k] = u
		}
	}
	for id, at := range lastUsed {
		if at.After(m.lastUsed[id]) {
			m.lastUsed[id] = at
		}
	}
	return fmt.Errorf("appkeys: flush usage: %w", err)
}

// Run flushes and prunes until ctx ends. interval and retentionDays are read
// before each use so a changed setting applies without a restart.
func (m *Meter) Run(ctx context.Context, logger *slog.Logger, s UsageStore, interval func(context.Context) time.Duration, retentionDays func(context.Context) int) {
	for {
		select {
		case <-ctx.Done():
			final, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			if err := m.Flush(final, s); err != nil {
				logger.WarnContext(final, "app key usage not saved", slog.String("error", err.Error()))
			}
			return
		case <-time.After(max(interval(ctx), time.Second)):
		}
		if err := m.Flush(ctx, s); err != nil {
			logger.WarnContext(ctx, "app key usage not saved", slog.String("error", err.Error()))
		}
		if days := retentionDays(ctx); days > 0 {
			if err := s.PruneDomainAPIKeyUsage(ctx, Day(time.Now().AddDate(0, 0, -days))); err != nil {
				logger.WarnContext(ctx, "old app key usage not removed", slog.String("error", err.Error()))
			}
		}
	}
}
