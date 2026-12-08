package alerting

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// EnvWakeFailureAlertWindow bounds how long an unrecovered wake failure keeps app_unhealthy firing.
const EnvWakeFailureAlertWindow = "APP_SLEEP_WAKE_ALERT_WINDOW"

const (
	defaultWakeFailureAlertWindow = 24 * time.Hour
	wakeFailureQueryTimeout       = 5 * time.Second
)

// FailedWakeLister is the store surface behind wake failure alerts; *store.DB satisfies it.
type FailedWakeLister interface {
	ListFailedWakes(ctx context.Context, since time.Time) ([]store.FailedWake, error)
}

type wakeAwareHealth struct {
	probes AppHealthSource
	wakes  FailedWakeLister
}

// WithFailedWakes reports apps that failed to wake through the app_unhealthy rule,
// which notifies once while firing however many requests retry.
func WithFailedWakes(probes AppHealthSource, wakes FailedWakeLister) AppHealthSource {
	// ref: dd10b05f3a43
	return wakeAwareHealth{probes: probes, wakes: wakes}
}

func (h wakeAwareHealth) UnhealthyApps() []UnhealthyApp {
	out := h.probes.UnhealthyApps()
	window := defaultWakeFailureAlertWindow
	if d, err := time.ParseDuration(os.Getenv(EnvWakeFailureAlertWindow)); err == nil && d > 0 {
		window = d
	}
	ctx, cancel := context.WithTimeout(context.Background(), wakeFailureQueryTimeout)
	defer cancel()
	failed, err := h.wakes.ListFailedWakes(ctx, time.Now().Add(-window))
	if err != nil {
		slog.Warn("alerting: list failed wakes failed", slog.String("error", err.Error()))
		return out
	}
	for _, f := range failed {
		out = append(out, UnhealthyApp{Container: f.ServiceName, Service: f.ServiceName, Since: f.At, Reason: "failed to wake: " + f.Detail})
	}
	return out
}
