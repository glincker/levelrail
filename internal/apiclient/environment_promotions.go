package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// PromotionApp is one app's change inside a recorded promotion.
type PromotionApp struct {
	App        string `json:"app"`
	FromImage  string `json:"from_image"`
	FromDigest string `json:"from_digest,omitempty"`
	ToImage    string `json:"to_image"`
	ToDigest   string `json:"to_digest,omitempty"`
	Result     string `json:"result"`
	Reason     string `json:"reason,omitempty"`
}

// EnvironmentPromotion is one history row of GET /api/v1/environments/{id}/promotions.
type EnvironmentPromotion struct {
	ID         string         `json:"id"`
	At         string         `json:"at"`
	By         string         `json:"by"`
	FromEnv    string         `json:"from_env,omitempty"`
	ToEnv      string         `json:"to_env"`
	Apps       []PromotionApp `json:"apps"`
	ApprovalID string         `json:"approval_id,omitempty"`
	UndoneBy   string         `json:"undone_by,omitempty"`
	UndoOf     string         `json:"undo_of,omitempty"`
}

// EnvironmentPromotionList is one page of promotion history.
type EnvironmentPromotionList struct {
	Items      []EnvironmentPromotion `json:"items"`
	NextCursor string                 `json:"next_cursor,omitempty"`
}

// PromotionUndoRequest is the body of the undo route.
type PromotionUndoRequest struct {
	DryRun  bool `json:"dry_run,omitempty"`
	Confirm bool `json:"confirm,omitempty"`
}

// PromotionUndoResult is the per-app plan or outcome of an undo.
type PromotionUndoResult struct {
	PromotionID   string         `json:"promotion_id"`
	DryRun        bool           `json:"dry_run"`
	NeedsApproval bool           `json:"needs_approval"`
	BatchID       string         `json:"batch_id,omitempty"`
	Apps          []PromotionApp `json:"apps"`
	Restored      int            `json:"restored"`
	Pending       int            `json:"pending"`
}

// ListEnvironmentPromotions calls GET /api/v1/environments/{id}/promotions.
func (c *Client) ListEnvironmentPromotions(ctx context.Context, environmentID string, limit int, cursor string) (EnvironmentPromotionList, error) {
	// ref: ddf2e1c5e3ed
	q := url.Values{}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if cursor != "" {
		q.Set("cursor", cursor)
	}
	path := "/api/v1/environments/" + url.PathEscape(environmentID) + "/promotions"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return getJSON[EnvironmentPromotionList](ctx, c, path)
}

// UndoEnvironmentPromotion calls POST /api/v1/environments/{id}/promotions/{promotionId}/undo.
func (c *Client) UndoEnvironmentPromotion(ctx context.Context, environmentID, promotionID string, req PromotionUndoRequest) (PromotionUndoResult, error) {
	var out PromotionUndoResult
	err := c.do(ctx, http.MethodPost, "/api/v1/environments/"+url.PathEscape(environmentID)+"/promotions/"+url.PathEscape(promotionID)+"/undo", req, &out)
	return out, err
}
