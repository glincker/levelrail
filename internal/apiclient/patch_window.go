package apiclient

import (
	"context"
	"net/http"
	"time"
)

// PatchWindow is a server's weekly security update window.
type PatchWindow struct {
	NodeID     string     `json:"node_id,omitempty"`
	Enabled    bool       `json:"enabled"`
	Weekdays   []int      `json:"weekdays"`
	StartHour  int        `json:"start_hour"`
	Hours      int        `json:"hours"`
	Timezone   string     `json:"timezone,omitempty"`
	Reboot     bool       `json:"reboot"`
	LastStatus string     `json:"last_status,omitempty"`
	LastDetail string     `json:"last_detail,omitempty"`
	LastRunAt  *time.Time `json:"last_run_at,omitempty"`
}

func patchWindowPath(node string) string {
	// ref: aa28581c5262
	return "/api/v1/nodes/" + PathEscape(node) + "/patch/window"
}

// GetPatchWindow reads the window.
func (c *Client) GetPatchWindow(ctx context.Context, node string) (PatchWindow, error) {
	return getJSON[PatchWindow](ctx, c, patchWindowPath(node))
}

// SetPatchWindow replaces it; Enabled false removes it.
func (c *Client) SetPatchWindow(ctx context.Context, node string, w PatchWindow) (PatchWindow, error) {
	var out PatchWindow
	err := c.do(ctx, http.MethodPut, patchWindowPath(node), w, &out)
	return out, err
}
