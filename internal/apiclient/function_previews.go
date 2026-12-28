package apiclient

import (
	"context"
)

// FunctionPreview is one pull request preview of a function.
type FunctionPreview struct {
	PRNumber int    `json:"pr_number"`
	Function string `json:"function"`
	Branch   string `json:"branch"`
	Status   string `json:"status"`
	URL      string `json:"url,omitempty"`
	OwnKV    bool   `json:"own_kv"`
}

// ListFunctionPreviews reads the previews of one function.
func (c *Client) ListFunctionPreviews(ctx context.Context, name string) ([]FunctionPreview, error) {
	// ref: 0265441a2e64
	return getJSON[[]FunctionPreview](ctx, c, "/api/v1/functions/"+PathEscape(name)+"/previews")
}
