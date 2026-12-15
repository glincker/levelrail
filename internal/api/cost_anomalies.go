package api

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/costbudget"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/usagecost"
)

const costAnomalyMaxDays = 30

// costAnomalyOptions reads the live thresholds; with no settings service the defaults apply.
func (rt *Router) costAnomalyOptions(ctx context.Context) costbudget.AnomalyOptions {
	// ref: 60654a919f29
	o := costbudget.AnomalyOptions{Multiplier: 3, MinAmount: 5, BaselineDays: 14}
	s := rt.runtimeSettings
	if s == nil {
		return o
	}
	if v, err := strconv.ParseFloat(strings.TrimSpace(s.String(ctx, runtimesettings.KeyCostsAnomalyMultiplier)), 64); err == nil {
		o.Multiplier = v
	}
	if v, err := strconv.ParseFloat(strings.TrimSpace(s.String(ctx, runtimesettings.KeyCostsAnomalyMinAmount)), 64); err == nil {
		o.MinAmount = v
	}
	if n := s.Int(ctx, runtimesettings.KeyCostsAnomalyBaselineDays); n > 0 {
		o.BaselineDays = n
	}
	return o
}

// costAnomalies judges each of the last days days against its own trailing baseline.
// keep, when set, limits the rows to what the caller may see.
func (rt *Router) costAnomalies(ctx context.Context, st usageCostStore, now time.Time, days int, keep func(usagecost.DailyCost) bool) ([]costbudget.Anomaly, costbudget.AnomalyOptions, error) {
	o := rt.costAnomalyOptions(ctx)
	if o.Multiplier <= 0 {
		return nil, o, nil
	}
	to := usagecost.StartOfDay(now).AddDate(0, 0, 1)
	period := usagecost.Period{From: to.AddDate(0, 0, -(o.BaselineDays + days)), To: to}
	rt.usageEnsureFresh(ctx, now)
	rows, err := rt.usageRows(ctx, st, period.From, period.To, now)
	if err != nil {
		return nil, o, fmt.Errorf("cost anomalies: rows: %w", err)
	}
	buckets := usagecost.Buckets(period, false)
	index := make(map[string]int, len(buckets))
	for i, b := range buckets {
		index[b] = i
	}
	series := map[string][]float64{}
	for _, r := range rows {
		if r.Kind != usagecost.KindApp && r.Kind != usagecost.KindDatabase {
			continue
		}
		if keep != nil && !keep(r) {
			continue
		}
		i, ok := index[r.Day]
		if !ok {
			continue
		}
		if series[r.Name] == nil {
			series[r.Name] = make([]float64, len(buckets))
		}
		series[r.Name][i] += r.Total()
	}
	return costbudget.DetectRecent(buckets, series, o, days), o, nil
}

// CostAnomalies feeds the cost_anomaly alert rule with today's anomalies, instance wide.
func (rt *Router) CostAnomalies(ctx context.Context) ([]costbudget.Anomaly, error) {
	st := rt.usageStore()
	if st == nil {
		return nil, nil
	}
	out, _, err := rt.costAnomalies(ctx, st, time.Now(), 1, nil)
	return out, err
}

type costAnomaliesResponse struct {
	Anomalies    []costbudget.Anomaly `json:"anomalies"`
	Currency     string               `json:"currency"`
	Multiplier   float64              `json:"multiplier"`
	MinAmount    float64              `json:"min_amount"`
	BaselineDays int                  `json:"baseline_days"`
	Days         int                  `json:"days"`
}

// handleCostAnomalies handles GET /api/v1/costs/anomalies?days=N: apps, and the total, whose
// daily cost is far above their trailing median, with the top driver of each.
func (rt *Router) handleCostAnomalies(w http.ResponseWriter, r *http.Request) {
	st := rt.usageStore()
	if st == nil {
		writeError(w, http.StatusNotImplemented, usageNotConfigured)
		return
	}
	days := 1
	if v := r.URL.Query().Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > costAnomalyMaxDays {
			writeError(w, http.StatusBadRequest, "days must be 1 to "+strconv.Itoa(costAnomalyMaxDays))
			return
		}
		days = n
	}
	ctx := r.Context()
	inv, err := rt.usageInventory(ctx)
	if err != nil {
		rt.internalError(w, "api: cost anomalies: inventory", err)
		return
	}
	keep, _, err := rt.usageRowFilter(r, inv)
	if err != nil {
		rt.internalError(w, "api: cost anomalies: visibility", err)
		return
	}
	found, o, err := rt.costAnomalies(ctx, st, time.Now(), days, keep)
	if err != nil {
		rt.internalError(w, "api: cost anomalies", err)
		return
	}
	settings, err := st.GetUsageCostSettings(ctx)
	if err != nil {
		rt.internalError(w, "api: cost anomalies: settings", err)
		return
	}
	if found == nil {
		found = []costbudget.Anomaly{}
	}
	writeJSON(w, http.StatusOK, costAnomaliesResponse{Anomalies: found, Currency: settings.Currency, Multiplier: o.Multiplier, MinAmount: o.MinAmount, BaselineDays: o.BaselineDays, Days: days})
}
