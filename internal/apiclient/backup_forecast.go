package apiclient

import (
	"context"
	"net/url"
	"strconv"
)

// BackupForecast is the growth and estimated price of one target.
type BackupForecast struct {
	Bytes           int64 `json:"bytes"`
	Objects         int64 `json:"objects"`
	MonthlyCents    int64 `json:"monthly_cents"`
	CentsPerTBMonth int   `json:"cents_per_tb_month"`
	SampleDays      int   `json:"sample_days"`
	BytesPerDay     int64 `json:"bytes_per_day"`
	Projections     []struct {
		Days         int   `json:"days"`
		Bytes        int64 `json:"bytes"`
		MonthlyCents int64 `json:"monthly_cents"`
	} `json:"projections"`
	DaysUntilFull *int `json:"days_until_full,omitempty"`
	WhatIf        *struct {
		Keep       int   `json:"keep"`
		Delete     int   `json:"delete_count"`
		FreedBytes int64 `json:"freed_bytes"`
	} `json:"what_if,omitempty"`
}

// ForecastBackupTarget fetches the forecast; keep and capacityGB are optional (0).
func (c *Client) ForecastBackupTarget(ctx context.Context, id string, keep, capacityGB int) (BackupForecast, error) {
	// ref: 93f977ba57dc
	q := url.Values{}
	if keep > 0 {
		q.Set("keep", strconv.Itoa(keep))
	}
	if capacityGB > 0 {
		q.Set("capacity_gb", strconv.Itoa(capacityGB))
	}
	path := backupTargetPath(id) + "/forecast"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return getJSON[BackupForecast](ctx, c, path)
}
