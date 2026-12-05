package apiclient

import "context"

// ModeSuggestion mirrors GET /api/v1/system/mode-suggestion.
type ModeSuggestion struct {
	Mode       *string `json:"mode"`
	Confidence string  `json:"confidence"`
	ReasonCode string  `json:"reason_code"`
	Reason     string  `json:"reason"`
}

// GetModeSuggestion calls GET /api/v1/system/mode-suggestion.
func (c *Client) GetModeSuggestion(ctx context.Context) (ModeSuggestion, error) {
	// ref: 0dae3a9dff57
	return getJSON[ModeSuggestion](ctx, c, "/api/v1/system/mode-suggestion")
}
