package apiclient

import (
	"context"
	"time"
)

// UpdateCenterUndo states how a pending update can be undone, if at all.
type UpdateCenterUndo struct {
	Kind string `json:"kind"`
	Note string `json:"note"`
}

// UpdateCenterBackup says whether a copy of what an update touches exists: yes, no, no_data or unknown.
type UpdateCenterBackup struct {
	State string     `json:"state"`
	At    *time.Time `json:"at,omitempty"`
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
	// Backup and CanApply mirror the server's per item answers.
	Backup   UpdateCenterBackup `json:"backup"`
	CanApply bool               `json:"can_apply,omitempty"`
	Bulk     bool               `json:"bulk,omitempty"`
	Skip     string             `json:"skip,omitempty"`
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
	// CheckedAt is the oldest reading behind the class, nil when its data has no time.
	CheckedAt *time.Time `json:"checked_at,omitempty"`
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
