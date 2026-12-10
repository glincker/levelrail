package apiclient

import "context"

// CoreStatus is which decision engine is in charge and what it has served.
type CoreStatus struct {
	Mode            string        `json:"mode"`
	Engine          string        `json:"engine"`
	EngineVersion   string        `json:"engine_version,omitempty"`
	ProtocolVersion int           `json:"protocol_version"`
	ProtocolMinor   int32         `json:"protocol_minor"`
	LastError       string        `json:"last_error,omitempty"`
	MultiNode       bool          `json:"multi_node"`
	DeliveryError   string        `json:"delivery_error,omitempty"`
	Services        []CoreService `json:"services"`
	Warnings        []string      `json:"warnings,omitempty"`
}

// CoreService is the per-decider usage counters.
type CoreService struct {
	Name           string `json:"name"`
	ServedByEngine uint64 `json:"served_by_engine"`
	FellBack       uint64 `json:"fell_back"`
	Refused        uint64 `json:"refused"`
	LastDecisionAt string `json:"last_decision_at,omitempty"`
}

// GetCoreStatus calls GET /api/v1/system/core.
func (c *Client) GetCoreStatus(ctx context.Context) (CoreStatus, error) {
	// ref: de66fb7bd094
	return getJSON[CoreStatus](ctx, c, "/api/v1/system/core")
}
