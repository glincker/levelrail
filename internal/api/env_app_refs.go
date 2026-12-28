package api

import (
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// appRefTarget is an app that can be referenced; a field with no value is not offered.
type appRefTarget struct {
	App         string `json:"app"`
	URL         string `json:"url,omitempty"`
	InternalURL string `json:"internal_url,omitempty"`
}

// appRefUse is one reference this app holds. No other part of the variable is returned.
type appRefUse struct {
	Key   string `json:"key"`
	App   string `json:"app"`
	Field string `json:"field"`
	Value string `json:"value,omitempty"`
	Error string `json:"error,omitempty"`
}

type appRefsResponse struct {
	Targets []appRefTarget `json:"targets"`
	Refs    []appRefUse    `json:"refs"`
}

func appEnvRefs(svc *store.DesiredService, all []store.DesiredService, canSee func(string) bool, autoHost func(string) (string, bool)) appRefsResponse {
	// ref: 299f554800eb
	out := appRefsResponse{Targets: []appRefTarget{}, Refs: []appRefUse{}}
	byName := map[string]*store.DesiredService{}
	for i := range all {
		t := &all[i]
		if t.ProjectID != svc.ProjectID || !canSee(t.Name) {
			continue
		}
		byName[t.Name] = t
		if t.Name == svc.Name {
			continue
		}
		e := appRefTarget{App: t.Name}
		e.URL, _ = application.AppRefValue(svc, t, spec.AppRefURL, autoHost)
		e.InternalURL, _ = application.AppRefValue(svc, t, spec.AppRefInternalURL, autoHost)
		if e.URL != "" || e.InternalURL != "" {
			out.Targets = append(out.Targets, e)
		}
	}
	for key, v := range svc.Env {
		for _, m := range spec.AppRefPattern.FindAllStringSubmatch(v, -1) {
			use := appRefUse{Key: key, App: m[1], Field: m[2]}
			var err error
			if t := byName[m[1]]; t == nil {
				use.Error = "no such app in this project"
			} else if use.Value, err = application.AppRefValue(svc, t, m[2], autoHost); err != nil {
				use.Error = err.Error()
			}
			out.Refs = append(out.Refs, use)
		}
	}
	slices.SortFunc(out.Targets, func(a, b appRefTarget) int { return strings.Compare(a.App, b.App) })
	slices.SortFunc(out.Refs, func(a, b appRefUse) int { return strings.Compare(a.Key, b.Key) })
	return out
}

// refuseAppRefSecret rejects ${apps.x.url} in a secret: secrets are never expanded.
func refuseAppRefSecret(w http.ResponseWriter, value string) bool {
	if !spec.AppRefPattern.MatchString(value) {
		return false
	}
	writeError(w, http.StatusBadRequest, "app references such as ${apps.web.url} are not expanded in secrets, use a plain variable")
	return true
}

// handleListAppRefs lists apps this app can reference in its variables.
// handleListAppRefs handles GET /api/v1/apps/{name}/env/app-refs.
func (rt *Router) handleListAppRefs(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: app refs: load app failed", err, slog.String("name", name))
		return
	}
	all, err := rt.apps.ListDesiredServices(r.Context())
	if err != nil {
		rt.internalError(w, "api: app refs: list apps failed", err)
		return
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: app refs: visibility", err)
		return
	}
	writeJSON(w, http.StatusOK, appEnvRefs(svc, all, canSee, rt.fallbackResolver(r.Context()).Domain))
}
