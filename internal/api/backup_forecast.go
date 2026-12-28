package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

type backupForecastDay struct {
	Day   string `json:"day"`
	Bytes int64  `json:"bytes"`
}

type backupForecastResponse struct {
	backup.Forecast
	Days []backupForecastDay `json:"history"`
	// WhatIf previews keeping only the newest N backups of each resource.
	WhatIf *backup.StorageRetentionPlan `json:"what_if,omitempty"`
}

// backupPriceCents is 0 for storage without a per byte bill (own disks, NAS, flat rate drives).
func (rt *Router) backupPriceCents(r *http.Request, t store.BackupTarget) int {
	// ref: 0ed5fedcfd53
	key := runtimesettings.KeyBackupPriceOther
	switch {
	case strings.HasPrefix(t.Endpoint, store.AzureEndpointScheme):
		key = runtimesettings.KeyBackupPriceAzure
	case store.NonS3TargetKind(t.Endpoint) != "" || t.Peer:
		return 0
	case t.Provider == store.BackupProviderAWS:
		key = runtimesettings.KeyBackupPriceAWS
	case t.Provider == store.BackupProviderR2:
		key = runtimesettings.KeyBackupPriceR2
	}
	return rt.runtimeSettings.Limit(r.Context(), key)
}

// handleBackupTargetForecast forecasts backup storage use and cost.
// handleBackupTargetForecast handles GET /api/v1/backup-targets/{id}/forecast?keep=N&capacity_gb=N.
func (rt *Router) handleBackupTargetForecast(w http.ResponseWriter, r *http.Request) {
	target, records, ok := rt.storageCheckTarget(w, r)
	if !ok {
		return
	}
	samples, ok := rt.backupTargets.(backup.SizeSampleStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "the forecast is not available on this control plane")
		return
	}
	num := func(name string) (int64, bool) {
		v := r.URL.Query().Get(name)
		if v == "" {
			return 0, true
		}
		n, err := strconv.ParseInt(v, 10, 64)
		return n, err == nil && n >= 0 && n <= 1e9
	}
	keep, okKeep := num("keep")
	capacityGB, okCap := num("capacity_gb")
	if !okKeep || !okCap {
		writeError(w, http.StatusBadRequest, "keep and capacity_gb must be whole numbers from 0")
		return
	}
	now := time.Now()
	f, err := backup.ForecastTarget(r.Context(), samples, target.ID, rt.backupPriceCents(r, target), capacityGB*1e9, now)
	if err != nil {
		rt.internalError(w, "api: backup forecast failed", err)
		return
	}
	res := backupForecastResponse{Forecast: f, Days: []backupForecastDay{}}
	for _, s := range f.History {
		res.Days = append(res.Days, backupForecastDay{Day: s.Day, Bytes: s.Bytes})
	}
	if keep > 0 {
		rows, err := records.ListBackupObjectRows(r.Context())
		if err != nil {
			rt.internalError(w, "api: backup forecast: list backups failed", err)
			return
		}
		policies, err := backup.VolumeRetentionPolicies(r.Context(), records, rows)
		if err != nil {
			rt.internalError(w, "api: backup forecast: read volume policies failed", err)
			return
		}
		plan := backup.PlanStorageRetention(rows, policies, target.ID, int(keep), 0, now)
		res.WhatIf = &plan
	}
	writeJSON(w, http.StatusOK, res)
}
