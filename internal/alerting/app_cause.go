package alerting

import (
	"context"
	"log/slog"

	"github.com/glincker/levelrail/internal/reconcile"
)

// AppConditionLookup returns an app's stored reconcile conditions.
type AppConditionLookup func(ctx context.Context, service string) ([]reconcile.Condition, error)

// CauseDescriber turns conditions into a cause and fix; noReason marks an app known only from its probe.
type CauseDescriber func(conditions []reconcile.Condition, noReason bool) (cause, fix string)

type causeAwareHealth struct {
	src      AppHealthSource
	lookup   AppConditionLookup
	describe CauseDescriber
}

// WithCauses adds the cause and fix to each unhealthy app.
func WithCauses(src AppHealthSource, lookup AppConditionLookup, describe CauseDescriber) AppHealthSource {
	// ref: f45e6a52beee
	return causeAwareHealth{src: src, lookup: lookup, describe: describe}
}

func (h causeAwareHealth) UnhealthyApps() []UnhealthyApp {
	out := h.src.UnhealthyApps()
	ctx, cancel := context.WithTimeout(context.Background(), wakeFailureQueryTimeout)
	defer cancel()
	for i := range out {
		conditions, err := h.lookup(ctx, out[i].Service)
		if err != nil {
			slog.Warn("alerting: read app conditions failed", slog.String("error", err.Error()))
		}
		if cause, fix := h.describe(conditions, out[i].Reason == ""); cause != "" {
			out[i].Cause, out[i].Fix = cause, fix
		}
	}
	return out
}
