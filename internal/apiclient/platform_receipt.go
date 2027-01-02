package apiclient

import (
	"context"
	"strconv"
	"time"
)

// ReceiptNotMeasured is the status of a figure with no stored record behind it.
const (
	ReceiptNotMeasured = "not_measured"
	ReceiptAtLeast     = "at_least"
)

// ReceiptCount is a number of things the platform did.
type ReceiptCount struct {
	Status string `json:"status"`
	Count  int    `json:"count"`
}

// ReceiptIdleSleep totals the sleeps started by the idle timeout.
type ReceiptIdleSleep struct {
	Status          string   `json:"status"`
	Sleeps          int      `json:"sleeps"`
	AsleepSeconds   int64    `json:"asleep_seconds"`
	MeasuredSeconds int64    `json:"measured_seconds"`
	MemoryGiBHours  *float64 `json:"memory_gib_hours"`
}

// ReceiptWakes covers wakes started by a request or a port connection.
type ReceiptWakes struct {
	Status string `json:"status"`
	Wakes  int    `json:"wakes"`
	Failed int    `json:"failed"`
	Timed  int    `json:"timed"`
	P50Ms  *int64 `json:"p50_ms"`
	P95Ms  *int64 `json:"p95_ms"`
}

// PlatformReceipt is what the platform did on its own between From and To.
type PlatformReceipt struct {
	From                 time.Time        `json:"from"`
	To                   time.Time        `json:"to"`
	IdleSleep            ReceiptIdleSleep `json:"idle_sleep"`
	UnhealthyRestarts    ReceiptCount     `json:"unhealthy_restarts"`
	StoppedRestarts      ReceiptCount     `json:"stopped_restarts"`
	AutoRollbacks        ReceiptCount     `json:"auto_rollbacks"`
	RestoreProvenBackups ReceiptCount     `json:"restore_proven_backups"`
	Wakes                ReceiptWakes     `json:"wakes"`
	RequestsServedOnWake ReceiptCount     `json:"requests_served_on_wake"`
}

// GetPlatformReceipt calls GET /api/v1/platform-receipt; days 0 uses the server default.
func (c *Client) GetPlatformReceipt(ctx context.Context, days int) (PlatformReceipt, error) {
	// ref: 48d00977d9c6
	path := "/api/v1/platform-receipt"
	if days != 0 {
		path += "?days=" + strconv.Itoa(days)
	}
	return getJSON[PlatformReceipt](ctx, c, path)
}
