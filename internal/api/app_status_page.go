package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/statuspage"
	"github.com/glincker/levelrail/internal/store"
)

type appStatusPageResource struct {
	App         string `json:"app"`
	Enabled     bool   `json:"enabled"`
	Title       string `json:"title"`
	PageEnabled bool   `json:"page_enabled"`
	PublicPath  string `json:"public_path"`
}

type setAppStatusPageRequest struct {
	Enabled bool   `json:"enabled"`
	Title   string `json:"title"`
}

// findAppStatusComponent returns the status page component that publishes one app, if any.
func (rt *Router) findAppStatusComponent(r *http.Request, app string) (store.StatusComponent, bool, error) {
	// ref: 9da0d9981a83
	list, err := rt.statusPage.ListStatusComponents(r.Context())
	if err != nil {
		return store.StatusComponent{}, false, err
	}
	for _, c := range list {
		if c.Kind == statuspage.KindApp && c.Target == app {
			return c, true, nil
		}
	}
	return store.StatusComponent{}, false, nil
}

func (rt *Router) appStatusPageResource(r *http.Request, app string, c store.StatusComponent, found bool) (appStatusPageResource, error) {
	settings, err := rt.statusPage.GetStatusPageSettings(r.Context())
	if err != nil {
		return appStatusPageResource{}, err
	}
	return appStatusPageResource{App: app, Enabled: found, Title: c.DisplayName, PageEnabled: settings.Enabled, PublicPath: "/public/status"}, nil
}

// handleGetAppStatusPage reports whether one app is published on the public status page.
func (rt *Router) handleGetAppStatusPage(w http.ResponseWriter, r *http.Request) {
	if !rt.statusPageReady(w) {
		return
	}
	app := r.PathValue("name")
	c, found, err := rt.findAppStatusComponent(r, app)
	if err != nil {
		rt.internalError(w, "api: get app status page: list failed", err)
		return
	}
	res, err := rt.appStatusPageResource(r, app, c, found)
	if err != nil {
		rt.internalError(w, "api: get app status page: settings failed", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// handleSetAppStatusPage publishes or withdraws one app on the public status page.
func (rt *Router) handleSetAppStatusPage(w http.ResponseWriter, r *http.Request) {
	if !rt.statusPageReady(w) {
		return
	}
	app := r.PathValue("name")
	req, ok := decodeJSON[setAppStatusPageRequest](w, r, 1<<14)
	if !ok {
		return
	}
	if _, err := rt.apps.GetDesiredService(r.Context(), app); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "unknown app")
		return
	} else if err != nil {
		rt.internalError(w, "api: set app status page: load app failed", err)
		return
	}
	c, found, err := rt.findAppStatusComponent(r, app)
	if err != nil {
		rt.internalError(w, "api: set app status page: list failed", err)
		return
	}
	title := strings.TrimSpace(req.Title)
	if len(title) > maxDisplayName {
		writeError(w, http.StatusBadRequest, "title is too long (at most 80 characters): it is the only name shown publicly")
		return
	}
	switch {
	case !req.Enabled && found:
		if err := rt.statusPage.DeleteStatusComponent(r.Context(), c.ID); err != nil {
			rt.internalError(w, "api: set app status page: delete failed", err)
			return
		}
		rt.statusView.Invalidate()
		rt.emitStatusComponentEvent(r.Context(), c, "deleted")
		found = false
	case req.Enabled:
		if !found {
			existing, err := rt.statusPage.ListStatusComponents(r.Context())
			if err != nil {
				rt.internalError(w, "api: set app status page: count failed", err)
				return
			}
			if len(existing) >= maxStatusComponents {
				writeError(w, http.StatusBadRequest, "too many components")
				return
			}
			id, err := store.NewStatusID("sc_")
			if err != nil {
				rt.internalError(w, "api: set app status page: mint id failed", err)
				return
			}
			c = store.StatusComponent{ID: id, Kind: statuspage.KindApp, Target: app, Position: len(existing)}
		}
		if title != "" || c.DisplayName == "" {
			c.DisplayName = title
		}
		if c.DisplayName == "" {
			c.DisplayName = app
		}
		if err := rt.statusPage.SaveStatusComponent(r.Context(), c); err != nil {
			rt.internalError(w, "api: set app status page: save failed", err)
			return
		}
		rt.statusView.Invalidate()
		change := "updated"
		if !found {
			change = "created"
		}
		rt.emitStatusComponentEvent(r.Context(), c, change)
		found = true
	}
	res, err := rt.appStatusPageResource(r, app, c, found)
	if err != nil {
		rt.internalError(w, "api: set app status page: settings failed", err)
		return
	}
	if !found {
		res.Title = ""
	}
	writeJSON(w, http.StatusOK, res)
}
