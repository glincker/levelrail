package apiclient

import (
	"context"
	"strconv"

	"github.com/glincker/levelrail/internal/diskhistory"
)

// DiskForecast mirrors the forecast block of GET /api/v1/system/disk/history.
type DiskForecast struct {
	DaysUntilFull    *float64 `json:"days_until_full"`
	DaysUntilFullMin *float64 `json:"days_until_full_min"`
	DaysUntilFullMax *float64 `json:"days_until_full_max"`
	BasisDays        int      `json:"basis_days"`
}

// DiskForecastRecord says how past forecasts compared with what happened.
type DiskForecastRecord struct {
	HorizonDays       int   `json:"horizon_days"`
	Checks            int   `json:"checks"`
	WithinRange       int   `json:"within_range"`
	MeanAbsErrorBytes int64 `json:"mean_abs_error_bytes"`
}

// DiskHistory mirrors GET /api/v1/system/disk/history.
type DiskHistory struct {
	Samples       []diskhistory.Sample `json:"samples"`
	Forecast      DiskForecast         `json:"forecast"`
	RetentionDays int                  `json:"retention_days"`
	TrackRecord   *DiskForecastRecord  `json:"track_record"`
}

// GetDiskHistory calls GET /api/v1/system/disk/history; days 0 lets the server pick its retention window.
func (c *Client) GetDiskHistory(ctx context.Context, days int) (DiskHistory, error) {
	path := "/api/v1/system/disk/history"
	if days > 0 {
		path += "?days=" + strconv.Itoa(days)
	}
	return getJSON[DiskHistory](ctx, c, path)
}
