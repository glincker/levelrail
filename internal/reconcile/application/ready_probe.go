package application

import (
	"log/slog"
	"os"
	"time"
)

// EnvReadinessFirstRequeue is the shortest delay between requeued readiness
// probes of a new release. At or above EnvReadinessRequeue the delay is fixed.
const EnvReadinessFirstRequeue = "APP_RECONCILE_READINESS_FIRST_REQUEUE"

const defaultReadinessFirstRequeue = 250 * time.Millisecond

func readinessFirstRequeue() time.Duration {
	// ref: bfd9e72d3ad0
	raw := os.Getenv(EnvReadinessFirstRequeue)
	if raw == "" {
		return defaultReadinessFirstRequeue
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		slog.Warn("reconcile: invalid first readiness requeue delay, using default", slog.String("env", EnvReadinessFirstRequeue), slog.String("value", raw), slog.String("default", defaultReadinessFirstRequeue.String()))
		return defaultReadinessFirstRequeue
	}
	return d
}

// readinessDelay probes a new candidate soon and slows as it ages, up to the
// normal delay. Age based, so it needs no counter across rebuilt controllers.
func (c *Controller) readinessDelay(target string) time.Duration {
	p, ok := c.pendingReady.get(c.serviceName, target)
	if !ok {
		return c.readinessRequeue
	}
	return min(max(readinessFirstRequeue(), time.Since(p.firstSeen)), c.readinessRequeue)
}
