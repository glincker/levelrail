package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/deliverystats"
	"github.com/glincker/levelrail/internal/store"
)

const (
	envDeliveryMaxWindow  = "APP_DELIVERY_MAX_WINDOW"
	envDeliveryScanLimit  = "APP_DELIVERY_SCAN_LIMIT"
	envDeliveryMinSamples = "APP_DELIVERY_MIN_SAMPLES"

	defaultDeliveryWindow     = 30 * 24 * time.Hour
	defaultDeliveryMaxWindow  = 365 * 24 * time.Hour
	defaultDeliveryScanLimit  = 20000
	defaultDeliveryMinSamples = 3
)

func init() {
	tenantRoutes["GET /api/v1/delivery-metrics"] = true
}

type deliveryStore interface {
	ListDeliveryAttempts(ctx context.Context, apps []string, since time.Time, limit int) ([]store.DeliveryAttempt, bool, error)
}

type deliveryAppMetrics struct {
	App string `json:"app"`
	deliverystats.Result
}

type deliveryMetricsResponse struct {
	Window string    `json:"window"`
	Since  time.Time `json:"since"`
	Until  time.Time `json:"until"`
	// CoveredSince is later than Since when the scan limit cut off older deploys.
	CoveredSince time.Time `json:"covered_since"`
	Truncated    bool      `json:"truncated"`
	MinSamples   int       `json:"min_samples"`
	AppsInScope  int       `json:"apps_in_scope"`
	deliverystats.Result
	Apps []deliveryAppMetrics `json:"apps"`
}

// parseDeliveryWindow accepts whole days ("30d") or a Go duration.
func parseDeliveryWindow(raw string, maxWindow time.Duration) (time.Duration, error) {
	if raw == "" {
		return min(defaultDeliveryWindow, maxWindow), nil
	}
	var d time.Duration
	if days, ok := strings.CutSuffix(raw, "d"); ok {
		n, err := strconv.Atoi(days)
		if err != nil || n <= 0 || n > int(maxWindow/(24*time.Hour)) {
			return 0, fmt.Errorf("window must be between 1d and %dd", int(maxWindow/(24*time.Hour)))
		}
		d = time.Duration(n) * 24 * time.Hour
	} else {
		var err error
		if d, err = time.ParseDuration(raw); err != nil {
			return 0, errors.New("window must be like 30d or 72h")
		}
	}
	if d < 24*time.Hour || d > maxWindow {
		return 0, fmt.Errorf("window must be between 1d and %dd", int(maxWindow/(24*time.Hour)))
	}
	return d, nil
}

// handleDeliveryMetrics handles GET /api/v1/delivery-metrics, over the apps
// the caller can read, narrowed by ?project and ?environment. AbilityRead.
func (rt *Router) handleDeliveryMetrics(w http.ResponseWriter, r *http.Request) {
	fs, ok := rt.apps.(appFilterStore)
	if !ok {
		rt.internalError(w, "api: delivery metrics: list apps", errNoFilteredList)
		return
	}
	canRead, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: delivery metrics: resolve caller", err)
		return
	}
	f := parseAppListFilter(r)
	names, err := fs.ListAppNamesFiltered(r.Context(), store.AppListFilter{ProjectID: f.ProjectID, Environment: f.Environment, Environments: f.Environments})
	if err != nil {
		rt.internalError(w, "api: delivery metrics: list apps", err)
		return
	}
	readable := make([]string, 0, len(names))
	for _, n := range names {
		if canRead(n) {
			readable = append(readable, n)
		}
	}
	rt.writeDeliveryMetrics(w, r, readable)
}

// handleAppDeliveryMetrics handles GET /api/v1/apps/{name}/delivery-metrics. AbilityRead.
func (rt *Router) handleAppDeliveryMetrics(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if _, err := rt.apps.GetDesiredService(r.Context(), name); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: delivery metrics: load app", err)
		return
	}
	rt.writeDeliveryMetrics(w, r, []string{name})
}

func (rt *Router) writeDeliveryMetrics(w http.ResponseWriter, r *http.Request, apps []string) {
	maxWindow := envDuration(envDeliveryMaxWindow, defaultDeliveryMaxWindow)
	window, err := parseDeliveryWindow(r.URL.Query().Get("window"), maxWindow)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ds, ok := rt.deployAttempts.(deliveryStore)
	if !ok {
		rt.internalError(w, "api: delivery metrics", errors.New("deploy history store cannot be scanned"))
		return
	}
	until := time.Now().UTC()
	since := until.Add(-window)
	rows, truncated, err := ds.ListDeliveryAttempts(r.Context(), apps, since, envInt(envDeliveryScanLimit, defaultDeliveryScanLimit))
	if err != nil {
		rt.internalError(w, "api: delivery metrics: read deploy history", err)
		return
	}
	out := buildDeliveryMetrics(rows, truncated, since, until, envInt(envDeliveryMinSamples, defaultDeliveryMinSamples))
	out.Window = fmt.Sprintf("%dh", int(window/time.Hour))
	out.AppsInScope = len(apps)
	writeJSON(w, http.StatusOK, out)
}

// buildDeliveryMetrics computes over the covered span, so a truncated scan never understates frequency.
func buildDeliveryMetrics(rows []store.DeliveryAttempt, truncated bool, since, until time.Time, minSamples int) deliveryMetricsResponse {
	covered := since
	if truncated && len(rows) > 0 {
		covered = rows[len(rows)-1].StartedAt
	}
	attempts := make([]deliverystats.Attempt, len(rows))
	for i, a := range rows {
		_, _, noted := parseRollbackNoteIn(a.Reason)
		attempts[i] = deliverystats.Attempt{
			App: a.ServiceName, CommitSHA: a.CommitSHA, Succeeded: a.Succeeded, FinishedAt: a.FinishedAt, CommitAt: a.CommitAt,
			Rollback: noted || a.Source == store.DeployAttemptSourceAutoRollback,
		}
	}
	o := deliverystats.Options{Since: covered, Until: until, MinSamples: minSamples}
	out := deliveryMetricsResponse{
		Since: since, Until: until, CoveredSince: covered, Truncated: truncated, MinSamples: minSamples,
		Result: deliverystats.Compute(attempts, o), Apps: []deliveryAppMetrics{},
	}
	for app, res := range deliverystats.ComputeByApp(attempts, o) {
		out.Apps = append(out.Apps, deliveryAppMetrics{App: app, Result: res})
	}
	sort.Slice(out.Apps, func(i, j int) bool {
		if out.Apps[i].Deployments != out.Apps[j].Deployments {
			return out.Apps[i].Deployments > out.Apps[j].Deployments
		}
		return out.Apps[i].App < out.Apps[j].App
	})
	return out
}

func parseRollbackNoteIn(reason string) (to string, keepConfig, ok bool) {
	i := strings.Index(reason, rollbackNoteMark)
	if i < 0 {
		return "", false, false
	}
	return parseRollbackNote(reason[i:])
}
