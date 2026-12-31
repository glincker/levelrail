package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"time"

	"github.com/glincker/levelrail/internal/failure"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// otherFailureCode groups the failures the classifier cannot name.
const otherFailureCode = "other"

func init() {
	tenantRoutes["GET /api/v1/delivery-failures"] = true
}

type failedAttemptStore interface {
	ListFailedDeployAttempts(ctx context.Context, apps []string, since time.Time, limit int) ([]store.DeployAttempt, bool, error)
}

type deliveryFailureReason struct {
	Code   string    `json:"code"`
	Count  int       `json:"count"`
	Apps   []string  `json:"apps"`
	LastAt time.Time `json:"last_at"`
}

type deliveryFailuresResponse struct {
	Window      string    `json:"window"`
	Since       time.Time `json:"since"`
	Until       time.Time `json:"until"`
	AppsInScope int       `json:"apps_in_scope"`
	Total       int       `json:"total"`
	// Truncated means the scan limit cut off older failures.
	Truncated bool                    `json:"truncated"`
	Reasons   []deliveryFailureReason `json:"reasons"`
}

// handleDeliveryFailures counts why deploys failed over the apps you can read, scoped like delivery metrics.
func (rt *Router) handleDeliveryFailures(w http.ResponseWriter, r *http.Request) {
	fs, ok := rt.apps.(appFilterStore)
	if !ok {
		rt.internalError(w, "api: delivery failures: list apps", errNoFilteredList)
		return
	}
	canRead, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: delivery failures: resolve caller", err)
		return
	}
	f := parseAppListFilter(r)
	names, err := fs.ListAppNamesFiltered(r.Context(), store.AppListFilter{ProjectID: f.ProjectID, Environment: f.Environment, Environments: f.Environments})
	if err != nil {
		rt.internalError(w, "api: delivery failures: list apps", err)
		return
	}
	readable := make([]string, 0, len(names))
	for _, n := range names {
		if canRead(n) {
			readable = append(readable, n)
		}
	}
	rt.writeDeliveryFailures(w, r, readable)
}

// handleAppDeliveryFailures lists the failed webhook and notification deliveries of one app.
func (rt *Router) handleAppDeliveryFailures(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if _, err := rt.apps.GetDesiredService(r.Context(), name); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: delivery failures: load app", err)
		return
	}
	rt.writeDeliveryFailures(w, r, []string{name})
}

func (rt *Router) writeDeliveryFailures(w http.ResponseWriter, r *http.Request, apps []string) {
	ctx := r.Context()
	window, err := parseDeliveryWindow(r.URL.Query().Get("window"), rt.runtimeSettings.Duration(ctx, runtimesettings.KeyDeliveryMaxWindow))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	fs, ok := rt.deployAttempts.(failedAttemptStore)
	if !ok {
		rt.internalError(w, "api: delivery failures", errors.New("deploy history store cannot be scanned"))
		return
	}
	until := time.Now().UTC()
	since := until.Add(-window)
	rows, truncated, err := fs.ListFailedDeployAttempts(ctx, apps, since, rt.runtimeSettings.Limit(ctx, runtimesettings.KeyDeliveryScanLimit))
	if err != nil {
		rt.internalError(w, "api: delivery failures: read deploy history", err)
		return
	}
	opts := failureOptions()
	byCode := map[string]*deliveryFailureReason{}
	for _, a := range rows {
		code := otherFailureCode
		if f, ok := failure.Classify(attemptFailureInput(a, rt.failingStep(a.ID)), opts); ok && f.Code != failure.CodeUnknown {
			code = f.Code
		}
		g := byCode[code]
		if g == nil {
			// Rows are newest first, so the first one seen is the latest.
			at := a.StartedAt
			if a.FinishedAt != nil {
				at = *a.FinishedAt
			}
			g = &deliveryFailureReason{Code: code, LastAt: at}
			byCode[code] = g
		}
		g.Count++
		if !slices.Contains(g.Apps, a.ServiceName) {
			g.Apps = append(g.Apps, a.ServiceName)
		}
	}
	out := deliveryFailuresResponse{
		Window: fmt.Sprintf("%dh", int(window/time.Hour)), Since: since, Until: until,
		AppsInScope: len(apps), Total: len(rows), Truncated: truncated, Reasons: []deliveryFailureReason{},
	}
	for _, g := range byCode {
		sort.Strings(g.Apps)
		out.Reasons = append(out.Reasons, *g)
	}
	sort.Slice(out.Reasons, func(i, j int) bool {
		if out.Reasons[i].Count != out.Reasons[j].Count {
			return out.Reasons[i].Count > out.Reasons[j].Count
		}
		return out.Reasons[i].Code < out.Reasons[j].Code
	})
	writeJSON(w, http.StatusOK, out)
}
