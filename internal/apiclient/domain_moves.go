package apiclient

import (
	"context"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/domainmove"
)

const domainMovesPath = "/api/v1/domains/moves"

// PlanDomainMove reads what moving to a new domain would do and changes nothing.
func (c *Client) PlanDomainMove(ctx context.Context, req domainmove.PlanRequest) (domainmove.Plan, error) {
	// ref: 393529163bb2
	var out domainmove.Plan
	err := c.do(ctx, http.MethodPost, domainMovesPath+"/plan", req, &out)
	return out, err
}

// StartDomainMove starts the plan named by its hash.
func (c *Client) StartDomainMove(ctx context.Context, req domainmove.StartRequest) (domainmove.Move, error) {
	var out domainmove.Move
	err := c.do(ctx, http.MethodPost, domainMovesPath, req, &out)
	return out, err
}

// ListDomainMoves lists the newest moves.
func (c *Client) ListDomainMoves(ctx context.Context) (domainmove.List, error) {
	return getJSON[domainmove.List](ctx, c, domainMovesPath)
}

// GetDomainMove reads one move.
func (c *Client) GetDomainMove(ctx context.Context, id string) (domainmove.Move, error) {
	return getJSON[domainmove.Move](ctx, c, domainMovesPath+"/"+PathEscape(id)+"/progress")
}

// ResumeDomainMove goes on with an interrupted or unfinished move.
func (c *Client) ResumeDomainMove(ctx context.Context, id string) (domainmove.Move, error) {
	var out domainmove.Move
	err := c.do(ctx, http.MethodPost, domainMovesPath+"/"+PathEscape(id)+"/resume", struct{}{}, &out)
	return out, err
}

// UndoDomainMove undoes a move as it was last shown.
func (c *Client) UndoDomainMove(ctx context.Context, id string, asOf time.Time) (domainmove.Move, error) {
	var out domainmove.Move
	err := c.do(ctx, http.MethodPost, domainMovesPath+"/"+PathEscape(id)+"/undo", map[string]time.Time{"as_of": asOf}, &out)
	return out, err
}
