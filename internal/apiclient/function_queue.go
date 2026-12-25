package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// FunctionQueue is how many calls of one function wait and why.
type FunctionQueue struct {
	Function       string     `json:"function"`
	Waiting        int        `json:"waiting"`
	Running        int        `json:"running"`
	GivenUp        int        `json:"given_up"`
	Retryable      int        `json:"retryable"`
	GivenUpRecent  int        `json:"given_up_last_day"`
	Hold           string     `json:"hold,omitempty"`
	Reason         string     `json:"reason,omitempty"`
	OldestWaiting  *time.Time `json:"oldest_waiting_at,omitempty"`
	ProbeAt        *time.Time `json:"next_probe_at,omitempty"`
	LastGiveUpNote string     `json:"last_give_up_note,omitempty"`
	UpToID         string     `json:"up_to_id,omitempty"`
	HeldMax        int        `json:"held_max"`
}

func functionQueuePath(name, action string) string {
	// ref: ed958fe4b543
	p := "/api/v1/functions/" + url.PathEscape(name) + "/queue"
	if action != "" {
		p += "/" + action
	}
	return p
}

// GetFunctionQueue reads the queue status of one function.
func (c *Client) GetFunctionQueue(ctx context.Context, name string) (FunctionQueue, error) {
	return getJSON[FunctionQueue](ctx, c, functionQueuePath(name, ""))
}

// FunctionQueueChange is how many calls a change touched and, for retry, how many did not fit.
type FunctionQueueChange struct {
	Calls int `json:"calls"`
	Left  int `json:"left"`
}

// ChangeFunctionQueue runs release, retry, skip or drop.
func (c *Client) ChangeFunctionQueue(ctx context.Context, name, action string, body map[string]any) (FunctionQueueChange, error) {
	var out FunctionQueueChange
	err := c.do(ctx, http.MethodPost, functionQueuePath(name, action), body, &out)
	return out, err
}
