package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// Label and URL sizes are protocol shape, not tunables; the per app count is a runtime setting.
const (
	appLinkLabelMaxChars = 60
	appLinkURLMaxBytes   = 2048
)

type appLinksStore interface {
	ListAppLinks(ctx context.Context, app string) ([]store.AppLink, error)
	AddAppLink(ctx context.Context, l store.AppLink, limit int) (store.AppLink, error)
	DeleteAppLink(ctx context.Context, app string, id int64) (bool, error)
}

type appLinksResource struct {
	App   string          `json:"app"`
	Links []store.AppLink `json:"links"`
	Max   int             `json:"max"`
}

type addAppLinkRequest struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

// validateAppLink keeps a link to a one line label and a plain https URL without credentials.
func validateAppLink(label, raw string) (string, string, error) {
	// ref: d2b4820a5916
	label, err := validateResourceDescription(label, appLinkLabelMaxChars)
	if err != nil {
		return "", "", errors.New(strings.Replace(err.Error(), "description", "label", 1))
	}
	if label == "" {
		return "", "", errors.New("label is required")
	}
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > appLinkURLMaxBytes || !utf8.ValidString(raw) {
		return "", "", fmt.Errorf("url is required and at most %d bytes", appLinkURLMaxBytes)
	}
	for _, r := range raw {
		if r <= ' ' || r == 0x7f {
			return "", "", errors.New("url must not contain spaces or control characters")
		}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return "", "", errors.New("url must be an https URL without credentials")
	}
	return label, raw, nil
}

func (rt *Router) appLinksMax(ctx context.Context) int {
	return rt.runtimeSettings.Limit(ctx, runtimesettings.KeyAppLinksMax)
}

// appLinksTarget answers 404 or 501 itself, so callers only see links of an existing app.
func (rt *Router) appLinksTarget(w http.ResponseWriter, r *http.Request) (appLinksStore, string, bool) {
	st, ok := rt.apps.(appLinksStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "app links are not available on this store")
		return nil, "", false
	}
	name := r.PathValue("name")
	if !rt.labelKindExists(w, r, store.LabelKindApp, name) {
		return nil, "", false
	}
	return st, name, true
}

func (rt *Router) writeAppLinks(w http.ResponseWriter, r *http.Request, st appLinksStore, name string) {
	links, err := st.ListAppLinks(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: app links: list", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, appLinksResource{App: name, Links: links, Max: rt.appLinksMax(r.Context())})
}

// handleListAppLinks handles GET /api/v1/apps/{name}/links.
func (rt *Router) handleListAppLinks(w http.ResponseWriter, r *http.Request) {
	st, name, ok := rt.appLinksTarget(w, r)
	if !ok {
		return
	}
	rt.writeAppLinks(w, r, st, name)
}

// handleAddAppLink handles POST /api/v1/apps/{name}/links.
func (rt *Router) handleAddAppLink(w http.ResponseWriter, r *http.Request) {
	st, name, ok := rt.appLinksTarget(w, r)
	if !ok {
		return
	}
	var req addAppLinkRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	label, link, err := validateAppLink(req.Label, req.URL)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	limit := rt.appLinksMax(r.Context())
	if _, err := st.AddAppLink(r.Context(), store.AppLink{App: name, Label: label, URL: link, CreatedBy: rt.eventActor(r)}, limit); errors.Is(err, store.ErrAppLinkLimit) {
		writeError(w, http.StatusConflict, fmt.Sprintf("an app can hold at most %d links; remove one first", limit))
		return
	} else if err != nil {
		rt.internalError(w, "api: app links: add", err, slog.String("name", name))
		return
	}
	rt.recordAppEvent(r, store.AppEvent{AppName: name, Kind: store.AppEventConfigChange, Title: "App link added", Detail: label})
	rt.writeAppLinks(w, r, st, name)
}

// handleDeleteAppLink handles DELETE /api/v1/apps/{name}/links/{id}.
func (rt *Router) handleDeleteAppLink(w http.ResponseWriter, r *http.Request) {
	st, name, ok := rt.appLinksTarget(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "link id must be a positive number")
		return
	}
	existed, err := st.DeleteAppLink(r.Context(), name, id)
	if err != nil {
		rt.internalError(w, "api: app links: delete", err, slog.String("name", name))
		return
	}
	if !existed {
		writeError(w, http.StatusNotFound, "link not found")
		return
	}
	rt.recordAppEvent(r, store.AppEvent{AppName: name, Kind: store.AppEventConfigChange, Title: "App link removed"})
	rt.writeAppLinks(w, r, st, name)
}
