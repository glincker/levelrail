package apiclient

import (
	"context"
	"net/http"
)

// DrillAssertion is the query a database's restore drills must satisfy.
type DrillAssertion struct {
	Query    string `json:"query"`
	Op       string `json:"op"`
	Expected string `json:"expected,omitempty"`
}

// GetDrillAssertion reads the assertion; an empty query means none.
func (c *Client) GetDrillAssertion(ctx context.Context, database string) (DrillAssertion, error) {
	// ref: f2cbc5ede14c
	return getJSON[DrillAssertion](ctx, c, dbPath(database, "/drill-assertion"))
}

// SetDrillAssertion saves the assertion; an empty query removes it.
func (c *Client) SetDrillAssertion(ctx context.Context, database string, a DrillAssertion) (DrillAssertion, error) {
	var out DrillAssertion
	err := c.do(ctx, http.MethodPut, dbPath(database, "/drill-assertion"), a, &out)
	return out, err
}
