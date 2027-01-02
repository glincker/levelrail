package apiclient

import (
	"context"
	"net/url"
	"time"
)

// FirstAnswerAnswered is the status of an app whose login page answered.
const FirstAnswerAnswered = "answered"

// FirstAnswer is one attempt at a new install's login page.
type FirstAnswer struct {
	Service string `json:"service"`
	Path    string `json:"path"`
	Status  string `json:"status"`
	TookMs  int64  `json:"took_ms,omitempty"`
	Code    int    `json:"code,omitempty"`
	Detail  string `json:"detail,omitempty"`
}

// GetAppFirstAnswer asks the app once; since is the install time that took_ms counts from.
func (c *Client) GetAppFirstAnswer(ctx context.Context, app string, since time.Time) (FirstAnswer, error) {
	// ref: 706bf1d8c90e
	return getJSON[FirstAnswer](ctx, c, "/api/v1/apps/"+url.PathEscape(app)+
		"/first-answer?since="+url.QueryEscape(since.UTC().Format(time.RFC3339)))
}
