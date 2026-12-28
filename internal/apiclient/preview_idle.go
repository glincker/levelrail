package apiclient

import (
	"context"
)

// PreviewIdle mirrors internal/api's previewIdleResource.
type PreviewIdle struct {
	PRNumber    int      `json:"pr_number"`
	App         string   `json:"preview_app"`
	Asleep      bool     `json:"asleep"`
	IdleMinutes int      `json:"idle_minutes"`
	FreedBytes  int64    `json:"freed_bytes"`
	GiBHours7d  *float64 `json:"memory_gib_hours_7d"`
}

// PreviewIdleReport is one app's sleeping previews and the memory they save.
type PreviewIdleReport struct {
	IdleSleepMinutes int           `json:"idle_sleep_minutes"`
	Previews         []PreviewIdle `json:"previews"`
	Asleep           int           `json:"asleep"`
	FreedBytes       int64         `json:"freed_bytes"`
	GiBHours7d       *float64      `json:"memory_gib_hours_7d"`
}

// GetPreviewIdleReport reads which previews of appName are asleep.
func (c *Client) GetPreviewIdleReport(ctx context.Context, appName string) (PreviewIdleReport, error) {
	// ref: d406f670397d
	return getJSON[PreviewIdleReport](ctx, c, "/api/v1/apps/"+PathEscape(appName)+"/previews/idle")
}
