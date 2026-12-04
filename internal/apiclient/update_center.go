package apiclient

import "context"

// UpdateCenterUndo states how a pending update can be undone, if at all.
type UpdateCenterUndo struct {
	Kind string `json:"kind"`
	Note string `json:"note"`
}

// UpdateCenterItem is one pending update.
type UpdateCenterItem struct {
	ID      string           `json:"id"`
	Name    string           `json:"name"`
	Current string           `json:"current,omitempty"`
	Target  string           `json:"target,omitempty"`
	Risk    string           `json:"risk"`
	Detail  string           `json:"detail,omitempty"`
	Undo    UpdateCenterUndo `json:"undo"`
	Link    string           `json:"link"`
}

// UpdateCenterClass groups pending updates of one kind.
type UpdateCenterClass struct {
	Class   string             `json:"class"`
	Status  string             `json:"status"`
	Pending int                `json:"pending"`
	Unknown int                `json:"unknown"`
	Checked int                `json:"checked"`
	Risk    string             `json:"risk,omitempty"`
	Note    string             `json:"note,omitempty"`
	Link    string             `json:"link"`
	Items   []UpdateCenterItem `json:"items"`
}

// UpdateCenter mirrors internal/api's updateCenterResource.
type UpdateCenter struct {
	Classes      []UpdateCenterClass `json:"classes"`
	PendingTotal int                 `json:"pending_total"`
	UnknownTotal int                 `json:"unknown_total"`
}

// GetUpdateCenter calls GET /api/v1/update-center.
func (c *Client) GetUpdateCenter(ctx context.Context) (UpdateCenter, error) {
	// ref: b702151dfe1d
	return getJSON[UpdateCenter](ctx, c, "/api/v1/update-center")
}
