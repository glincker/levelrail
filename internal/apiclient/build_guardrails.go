package apiclient

import (
	"context"
	"fmt"
	"net/http"
)

// BuildGuardrailCapacity is what a build node has and what is left for builds.
type BuildGuardrailCapacity struct {
	CPUs           int `json:"cpus"`
	RAMMB          int `json:"ram_mb"`
	AppsMB         int `json:"apps_mb"`
	ControlPlaneMB int `json:"control_plane_mb"`
	ReserveMB      int `json:"reserve_mb"`
	PoolMB         int `json:"pool_mb"`
}

// BuildGuardrailEnvelope is the safe range of a node.
type BuildGuardrailEnvelope struct {
	MaxConcurrent     int  `json:"max_concurrent"`
	MemoryMB          int  `json:"memory_mb"`
	CPUMillis         int  `json:"cpu_millis"`
	TimeoutSeconds    int  `json:"timeout_seconds"`
	MaxTimeoutSeconds int  `json:"max_timeout_seconds"`
	Exhausted         bool `json:"exhausted"`
}

// BuildGuardrailCeilings are the hard ceilings of a node; 0 means unknown.
type BuildGuardrailCeilings struct {
	MaxConcurrent  int `json:"max_concurrent"`
	MemoryTotalMB  int `json:"memory_total_mb"`
	TimeoutSeconds int `json:"timeout_seconds"`
}

// BuildGuardrailEffective is the limits in effect.
type BuildGuardrailEffective struct {
	MaxConcurrent  int  `json:"max_concurrent"`
	TimeoutSeconds int  `json:"timeout_seconds"`
	MemoryMB       int  `json:"memory_mb"`
	CPUMillis      int  `json:"cpu_millis"`
	MaxWaitSeconds int  `json:"max_wait_seconds"`
	PressureShed   bool `json:"pressure_shed"`
}

// BuildGuardrailFinding explains why a field is not at a safe default.
type BuildGuardrailFinding struct {
	Field       string `json:"field"`
	Level       string `json:"level"`
	PastCeiling bool   `json:"past_ceiling"`
	Message     string `json:"message"`
}

// BuildGuardrailNode is one build node's profile and level.
type BuildGuardrailNode struct {
	ID          string                  `json:"id"`
	Name        string                  `json:"name"`
	Local       bool                    `json:"local"`
	Tier        string                  `json:"tier"`
	Known       bool                    `json:"known"`
	Level       string                  `json:"level"`
	Enforcement string                  `json:"enforcement"`
	Capacity    BuildGuardrailCapacity  `json:"capacity"`
	Envelope    BuildGuardrailEnvelope  `json:"envelope"`
	Ceilings    BuildGuardrailCeilings  `json:"ceilings"`
	Effective   BuildGuardrailEffective `json:"effective"`
	Findings    []BuildGuardrailFinding `json:"findings"`
}

// BuildGuardrails is the response of GET /api/v1/build-guardrails.
type BuildGuardrails struct {
	Level string               `json:"level"`
	Nodes []BuildGuardrailNode `json:"nodes"`
}

// GetBuildGuardrails reads per node build capacity and the level of the limits in effect.
func (c *Client) GetBuildGuardrails(ctx context.Context) (BuildGuardrails, error) {
	// ref: c732157bcf38
	var out BuildGuardrails
	if err := c.do(ctx, http.MethodGet, "/api/v1/build-guardrails", nil, &out); err != nil {
		return BuildGuardrails{}, fmt.Errorf("apiclient: get build guardrails: %w", err)
	}
	return out, nil
}
