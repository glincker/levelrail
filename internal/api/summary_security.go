package api

import (
	"context"
	"net/http"
	"time"
)

type securitySummaryResponse struct {
	Score  int           `json:"score"`
	Grade  string        `json:"grade"`
	Counts postureCounts `json:"counts"`
	// Exposure is nil when the exposure audit could not run.
	Exposure    *securitySummaryExposure `json:"exposure,omitempty"`
	Policy      securitySummaryPolicy    `json:"policy"`
	GeneratedAt string                   `json:"generated_at"`
}

type securitySummaryExposure struct {
	Attention int `json:"attention"`
	DockerAPI int `json:"docker_api"`
}

type securitySummaryPolicy struct {
	ApprovalScope        string `json:"approval_scope"`
	NewDeviceApproval    bool   `json:"new_device_approval"`
	MaxTokenLifetimeDays int    `json:"max_token_lifetime_days"`
	DisableUnusedDays    int    `json:"disable_unused_days"`
}

// handleSecuritySummary handles GET /api/v1/security/summary: posture counts by
// severity, exposure audit counts and the session and token policy, no item names.
func (rt *Router) handleSecuritySummary(w http.ResponseWriter, r *http.Request) {
	key, err := rt.summaryScopeKey(r, "security")
	if err != nil {
		rt.internalError(w, "api: security summary: resolve caller failed", err)
		return
	}
	v, err := rt.cachedSummary(r.Context(), key, func(ctx context.Context) (any, error) {
		now := time.Now()
		items, at := rt.posture(ctx, now)
		score := postureScore(items)
		out := securitySummaryResponse{Score: score, Grade: postureGrade(score), Counts: countPosture(items), GeneratedAt: at.UTC().Format(time.RFC3339)}
		c := &rt.sec.posture
		c.mu.Lock()
		if c.exposure != nil {
			out.Exposure = &securitySummaryExposure{Attention: c.exposure.Attention, DockerAPI: c.exposure.DockerAPI}
		}
		c.mu.Unlock()
		p, _, err := rt.effectiveSecurityPolicy(ctx)
		if err != nil {
			return nil, err
		}
		out.Policy = securitySummaryPolicy{ApprovalScope: p.ApprovalScope, NewDeviceApproval: rt.newDeviceApproval,
			MaxTokenLifetimeDays: p.MaxTokenLifetimeDays, DisableUnusedDays: p.DisableUnusedDays}
		return out, nil
	})
	if err != nil {
		rt.internalError(w, "api: security summary failed", err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}
