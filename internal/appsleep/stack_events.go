package appsleep

import (
	"context"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// SleepRecorded stops name (with its stack) and records a slept event, each with
// its own use, for every service that stopped. base carries time, reason and actor.
func SleepRecorded(ctx context.Context, sleep interface {
	// ref: 6853efe7b977
	SetAppSleeping(ctx context.Context, serviceName string, sleeping bool, now time.Time) error
}, apps Apps, nudger Nudger, es EventStore, logger *slog.Logger, name string, base store.SleepEvent, measure func(context.Context, *store.DesiredService) Usage) error {
	targets := []string{name}
	if StackEnabled(ctx) {
		targets = stackMembers(ctx, apps, name)
	}
	var events []store.SleepEvent
	for _, m := range targets {
		svc, err := apps.GetDesiredService(ctx, m)
		if m != name && (err != nil || svc.Suspended) {
			continue
		}
		e := base
		e.ServiceName, e.Kind = m, store.SleepEventSlept
		// Sample first: stopping the service removes its container.
		if err == nil && measure != nil {
			u := measure(ctx, svc)
			e.MemoryBytes, e.CPUPercent = u.MemoryBytes, u.CPUPercent
			// A nap keeps memory until a reclaim measures what it freed.
			if naps(ctx, sleep, name, m) {
				e.MemoryBytes = nil
			}
		}
		events = append(events, e)
	}
	if err := Sleep(ctx, sleep, apps, nudger, name, base.At); err != nil {
		return err
	}
	for _, e := range events {
		Record(ctx, es, logger, e)
	}
	return nil
}

// recordCompanionWake closes the slept event of a service woken alongside another.
func recordCompanionWake(ctx context.Context, sleep any, name string, slept, now time.Time) {
	if es, ok := sleep.(EventStore); ok {
		Record(ctx, es, slog.Default(), WokeEvent(name, store.SleepReasonStack, "system", slept, now))
	}
}
