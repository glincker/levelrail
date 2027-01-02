package api

import (
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"

	"github.com/glincker/levelrail/internal/store"
)

func init() {
	// ref: 6a9747e200db
	// Every app with forms is checked against the caller's teams, like the per app routes.
	tenantRoutes["GET /api/v1/apps-form-submissions"] = true
}

type fleetFormSubmissionResource struct {
	formSubmissionResource
	App  string `json:"app"`
	Form string `json:"form"`
}

type fleetFormSubmissionsResponse struct {
	Submissions []fleetFormSubmissionResource `json:"submissions"`
	// Denied means an app the caller can read has entries they may not.
	Denied bool `json:"denied"`
	// Unreadable lists apps with an entry that was skipped because it could not be read.
	Unreadable []string `json:"unreadable,omitempty"`
}

// handleFleetFormSubmissions returns the newest form entries (?limit=n, spam left out) across
// every app whose per app inbox the caller could read.
func (rt *Router) handleFleetFormSubmissions(w http.ResponseWriter, r *http.Request) {
	if !rt.formsAvailable(w) {
		return
	}
	limit := formSubmissionsMaxLimit
	if n, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && n > 0 {
		limit = min(n, formSubmissionsMaxLimit)
	}
	readable, err := rt.perAppReadDecision(r)
	if err != nil {
		rt.internalError(w, "api: fleet form submissions: resolve caller", err)
		return
	}
	sensitive, err := rt.perAppDecision(r, AbilityReadSensitive)
	if err != nil {
		rt.internalError(w, "api: fleet form submissions: resolve caller", err)
		return
	}
	apps, err := rt.forms.ListFormSubmissionApps(r.Context())
	if err != nil {
		rt.internalError(w, "api: fleet form submissions: list apps", err)
		return
	}
	out := fleetFormSubmissionsResponse{Submissions: []fleetFormSubmissionResource{}}
	var allowed []string
	for _, app := range apps {
		ok, err := readable(app)
		if err != nil {
			rt.internalError(w, "api: fleet form submissions: authorize", err, slog.String("name", app))
			return
		}
		if !ok {
			continue
		}
		if _, err := rt.apps.GetDesiredService(r.Context(), app); errors.Is(err, store.ErrServiceNotFound) {
			continue
		} else if err != nil {
			rt.internalError(w, "api: fleet form submissions: load app", err, slog.String("name", app))
			return
		}
		ok, err = sensitive(app)
		if err != nil {
			rt.internalError(w, "api: fleet form submissions: authorize", err, slog.String("name", app))
			return
		}
		if !ok {
			out.Denied = true
			continue
		}
		allowed = append(allowed, app)
	}
	// Apps are filtered before the limit, so hidden entries never crowd out visible ones.
	rows, err := rt.forms.ListRecentFormSubmissions(r.Context(), allowed, limit)
	if err != nil {
		rt.internalError(w, "api: fleet form submissions: list", err)
		return
	}
	for _, s := range rows {
		if s.Unreadable {
			if !slices.Contains(out.Unreadable, s.AppName) {
				out.Unreadable = append(out.Unreadable, s.AppName)
			}
			continue
		}
		out.Submissions = append(out.Submissions, fleetFormSubmissionResource{
			formSubmissionResource: submissionView(s.FormSubmission), App: s.AppName, Form: s.FormName,
		})
	}
	writeJSON(w, http.StatusOK, out)
}
