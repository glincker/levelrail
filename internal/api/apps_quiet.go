package api

import (
	"cmp"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/telemetry"
)

const (
	keyQuietDays = "apps.quiet_days"
	maxQuietDays = 90

	quietStatusQuiet   = "quiet"
	quietStatusUnknown = "unknown"

	quietReasonNoDomain    = "no_domain"
	quietReasonNoTelemetry = "no_telemetry"
)

func init() {
	runtimesettings.Register(runtimesettings.Definition{
		Key: keyQuietDays, Category: runtimesettings.CategoryObservability, Kind: runtimesettings.KindInt, Default: "30",
		Apply: runtimesettings.ApplyLive, CheckValue: func(v string) error {
			_, err := parseQuietDays(v)
			return err
		},
		Title:       "Quiet app days",
		Description: "An app counts as quiet after this many days with no deploy and no web traffic, from 1 to 90.",
	})
}

func parseQuietDays(v string) (int, error) {
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > maxQuietDays {
		return 0, errQuietDays
	}
	return n, nil
}

type quietError string

func (e quietError) Error() string { return string(e) }

const errQuietDays = quietError("days must be a whole number from 1 to 90")

type quietApp struct {
	Name         string     `json:"name"`
	Status       string     `json:"status"`
	Reason       string     `json:"reason,omitempty"`
	LastDeployAt *time.Time `json:"last_deploy_at,omitempty"`
}

type quietAppsResponse struct {
	Days      int        `json:"days"`
	Apps      []quietApp `json:"apps"`
	Truncated bool       `json:"truncated"`
}

func (rt *Router) quietDays(r *http.Request) (int, error) {
	if v := r.URL.Query().Get("days"); v != "" {
		return parseQuietDays(v)
	}
	if rt.runtimeSettings == nil {
		return 30, nil
	}
	return rt.runtimeSettings.Int(r.Context(), keyQuietDays), nil
}

// handleQuietApps lists readable apps not deployed in N days that also took
// no web traffic. An app whose traffic cannot be
// observed is reported as unknown, never as quiet.
func (rt *Router) handleQuietApps(w http.ResponseWriter, r *http.Request) {
	days, err := rt.quietDays(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	canSee, err := rt.scopedAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: quiet apps: visibility", err)
		return
	}
	svcs, err := rt.apps.ListDesiredServices(r.Context())
	if err != nil {
		rt.internalError(w, "api: quiet apps: list apps", err)
		return
	}
	src, ok := rt.deployAttempts.(latestDeployActivitySource)
	if !ok {
		writeError(w, http.StatusNotImplemented, "deploy history is not available on this control plane")
		return
	}
	lastDeploy, err := src.LatestDeployActivity(r.Context())
	if err != nil {
		rt.internalError(w, "api: quiet apps: deploy activity", err)
		return
	}
	owners, err := rt.domainOwners(r.Context())
	if err != nil {
		rt.internalError(w, "api: quiet apps: domains", err)
		return
	}
	routed := map[string]bool{}
	for _, apps := range owners {
		for _, a := range apps {
			routed[a] = true
		}
	}

	now := time.Now()
	window := time.Duration(days) * 24 * time.Hour
	var names []string
	for _, s := range svcs {
		at, deployed := lastDeploy[s.Name]
		if canSee(s.Name) && (!deployed || now.Sub(at) >= window) {
			names = append(names, s.Name)
		}
	}
	slices.Sort(names)
	out := quietAppsResponse{Days: days, Apps: []quietApp{}}
	if limit := rt.batchMetricsMax(r.Context()); len(names) > limit {
		names, out.Truncated = names[:limit], true
	}

	var observable []string
	for _, n := range names {
		if routed[n] {
			observable = append(observable, n)
		}
	}
	var traffic map[string]telemetry.RequestOverview
	if rt.telemetry != nil && len(observable) > 0 {
		traffic, err = telemetry.RequestOverviewsLean(r.Context(), rt.telemetry, observable, window, window, now)
		if err != nil {
			rt.logger.Warn("api: quiet apps: traffic unavailable", slog.String("error", err.Error()))
			traffic = nil
		}
	}

	for _, n := range names {
		row := quietApp{Name: n, Status: quietStatusQuiet}
		ov, known := traffic[n]
		switch {
		case !routed[n]:
			row.Status, row.Reason = quietStatusUnknown, quietReasonNoDomain
		case !known:
			row.Status, row.Reason = quietStatusUnknown, quietReasonNoTelemetry
		case ov.Summary.HasTraffic:
			continue
		}
		if at, ok := lastDeploy[n]; ok {
			row.LastDeployAt = &at
		}
		out.Apps = append(out.Apps, row)
	}
	// Quiet before unknown, then longest untouched first.
	slices.SortStableFunc(out.Apps, func(a, b quietApp) int {
		var at, bt time.Time
		if a.LastDeployAt != nil {
			at = *a.LastDeployAt
		}
		if b.LastDeployAt != nil {
			bt = *b.LastDeployAt
		}
		return cmp.Or(cmp.Compare(a.Status, b.Status), at.Compare(bt))
	})
	writeJSON(w, http.StatusOK, out)
}
