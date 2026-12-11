package alerting

import (
	"context"
	"log/slog"

	"github.com/glincker/levelrail/internal/diagnose"
	"github.com/glincker/levelrail/internal/reconcile"
)

// AppConditionLookup returns an app's stored reconcile conditions.
type AppConditionLookup func(ctx context.Context, service string) ([]reconcile.Condition, error)

type causeAwareHealth struct {
	src    AppHealthSource
	lookup AppConditionLookup
}

// WithCauses adds the cause and fix to each unhealthy app. Condition messages are left out of external channels.
func WithCauses(src AppHealthSource, lookup AppConditionLookup) AppHealthSource {
	// ref: f45e6a52beee
	return causeAwareHealth{src: src, lookup: lookup}
}

func (h causeAwareHealth) UnhealthyApps() []UnhealthyApp {
	out := h.src.UnhealthyApps()
	ctx, cancel := context.WithTimeout(context.Background(), wakeFailureQueryTimeout)
	defer cancel()
	for i := range out {
		reason := failingReason(ctx, h.lookup, out[i].Service)
		if reason == "" && out[i].Reason == "" {
			reason = diagnose.ReasonHealthCheckFailing
		}
		if reason == "" {
			continue
		}
		c := diagnose.ForCondition(reason, "")
		out[i].Cause, out[i].Fix = c.Cause, c.FixLabel
	}
	return out
}

func failingReason(ctx context.Context, lookup AppConditionLookup, service string) string {
	conditions, err := lookup(ctx, service)
	if err != nil {
		slog.Warn("alerting: read app conditions failed", slog.String("error", err.Error()))
		return ""
	}
	reason := ""
	for _, c := range conditions {
		if c.Status != reconcile.ConditionFalse {
			continue
		}
		if c.Type == reconcile.ConditionTypeReady {
			return diagnose.RefineReason(c.Reason, c.Message)
		}
		if reason == "" {
			reason = diagnose.RefineReason(c.Reason, c.Message)
		}
	}
	return reason
}
