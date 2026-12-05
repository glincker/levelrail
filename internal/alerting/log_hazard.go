package alerting

import (
	"context"
	"strings"
	"time"
)

// KindDockerLogHazard fires while the host has a setup that wedges Docker log handling.
const KindDockerLogHazard Kind = "docker_log_hazard"

// SetLogHazards enables docker_log_hazard rules; known false means the host could not be checked.
func (e *Engine) SetLogHazards(probe func(context.Context) (notices []string, known bool)) {
	// ref: efb2751d5f1f
	e.logHazards = probe
}

// evaluateLogHazard keeps the previous state when the host cannot be checked, so it never recovers blind.
func (e *Engine) evaluateLogHazard(ctx context.Context, r Rule, now time.Time) (Rule, string) {
	if e.logHazards != nil {
		if notices, known := e.logHazards(ctx); known {
			r.LastEvaluatedAt = &now
			return advanceState(r, r, len(notices) > 0, r.ForDuration, now), strings.Join(notices, "; ")
		}
	}
	r.LastEvaluatedAt = &now
	return r, ""
}
