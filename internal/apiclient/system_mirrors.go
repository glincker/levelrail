package apiclient

import "context"

// MirrorHealth is one fallback mirror's probe result.
type MirrorHealth struct {
	Entry     string `json:"entry"`
	OK        bool   `json:"ok"`
	Tag       string `json:"tag"`
	LatencyMS int64  `json:"latency_ms"`
	Behind    bool   `json:"behind"`
	Error     string `json:"error"`

	LastServedAt        string `json:"last_served_at"`
	ConsecutiveFailures int    `json:"consecutive_failures"`
	FailoverState       string `json:"failover_state"`
}

// GetSystemMirrors calls GET /api/v1/system/mirrors.
func (c *Client) GetSystemMirrors(ctx context.Context) ([]MirrorHealth, error) {
	// ref: 55d4d5ee5706
	// ref: 5b0d8e21c7a9
	out, err := getJSON[struct {
		Mirrors []MirrorHealth `json:"mirrors"`
	}](ctx, c, "/api/v1/system/mirrors")
	return out.Mirrors, err
}
