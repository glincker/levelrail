package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/statuspage"
	"github.com/glincker/levelrail/internal/store"
)

var statusSlugRe = lazyre.New(`^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$`)

// servePublicStatusPage serves one extra page. Unknown, disabled and malformed
// slugs answer the same 404, before any password prompt.
func (rt *Router) servePublicStatusPage(w http.ResponseWriter, r *http.Request, format string) {
	// ref: 88e745f49c36
	if !rt.allowPublicStatus(w, r) {
		return
	}
	slug := r.PathValue("slug")
	if !statusSlugRe.MatchString(slug) {
		http.NotFound(w, r)
		return
	}
	p, err := rt.statusPage.GetStatusPageBySlug(r.Context(), slug)
	if errors.Is(err, store.ErrStatusPageNotFound) || (err == nil && !p.Enabled) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		rt.logger.Error("api: public status page: load failed", "error", err.Error())
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	protected, ok := rt.statusPasswordAccess(w, r, p.ID, p.PasswordHash, "Status page "+p.Slug)
	if !ok {
		return
	}
	v, err := rt.statusView.PageView(r.Context(), p, format == "history" || format == "incident")
	if err != nil {
		rt.logger.Error("api: public status page: build view failed", "error", err.Error())
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	rt.writePublicStatus(w, r, format, v, statuspage.SubPagePath+p.Slug, protected)
}

func (rt *Router) statusSubPageHandler(format string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { rt.servePublicStatusPage(w, r, format) }
}

type statusSubPageRequest struct {
	Slug        *string `json:"slug"`
	Enabled     *bool   `json:"enabled"`
	Title       *string `json:"title"`
	Description *string `json:"description"`
	Accent      *string `json:"accent"`
	LogoURL     *string `json:"logo_url"`
	About       *string `json:"about"`
	Website     *string `json:"website"`
	NoIndex     *bool   `json:"noindex"`
	PoweredBy   *bool   `json:"powered_by"`
	// Password sets the page password; empty removes it, omitted keeps it.
	Password *string `json:"password"`
}

type statusSubPageResource struct {
	ID                string   `json:"id"`
	Slug              string   `json:"slug"`
	Enabled           bool     `json:"enabled"`
	Title             string   `json:"title"`
	Description       string   `json:"description"`
	Accent            string   `json:"accent"`
	LogoURL           string   `json:"logo_url"`
	About             string   `json:"about"`
	Website           string   `json:"website"`
	NoIndex           bool     `json:"noindex"`
	PoweredBy         bool     `json:"powered_by"`
	PasswordProtected bool     `json:"has_password"`
	PublicPath        string   `json:"public_path"`
	ComponentIDs      []string `json:"component_ids"`
}

type statusSubPageComponentsRequest struct {
	ComponentIDs []string `json:"component_ids"`
}

func (rt *Router) statusSubPageResources(ctx context.Context, pages []store.StatusSubPage) ([]statusSubPageResource, error) {
	owner, err := rt.statusPage.StatusComponentPages(ctx)
	if err != nil {
		return nil, err
	}
	comps, err := rt.statusPage.ListStatusComponents(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]statusSubPageResource, 0, len(pages))
	for _, p := range pages {
		ids := []string{}
		for _, c := range comps {
			if owner[c.ID] == p.ID {
				ids = append(ids, c.ID)
			}
		}
		out = append(out, statusSubPageResource{ID: p.ID, Slug: p.Slug, Enabled: p.Enabled, Title: p.Title, Description: p.Description,
			Accent: p.Accent, LogoURL: p.LogoURL, About: p.About, Website: p.Website, NoIndex: p.NoIndex, PoweredBy: p.PoweredBy,
			PasswordProtected: p.PasswordHash != "", PublicPath: statuspage.SubPagePath + p.Slug, ComponentIDs: ids})
	}
	return out, nil
}

func (rt *Router) writeStatusSubPage(w http.ResponseWriter, r *http.Request, status int, id string) {
	p, err := rt.statusPage.GetStatusPage(r.Context(), id)
	if err != nil {
		rt.statusSubPageError(w, "api: read status page failed", err)
		return
	}
	out, err := rt.statusSubPageResources(r.Context(), []store.StatusSubPage{p})
	if err != nil {
		rt.internalError(w, "api: read status page components failed", err)
		return
	}
	writeJSON(w, status, out[0])
}

func (rt *Router) statusSubPageError(w http.ResponseWriter, context string, err error) {
	switch {
	case errors.Is(err, store.ErrStatusPageNotFound):
		writeError(w, http.StatusNotFound, "status page not found")
	case errors.Is(err, store.ErrStatusComponentNotFound):
		writeError(w, http.StatusBadRequest, "component not found")
	case errors.Is(err, store.ErrStatusPageSlugTaken):
		writeError(w, http.StatusConflict, "slug is already used")
	case errors.Is(err, store.ErrStatusPageInUse):
		writeError(w, http.StatusConflict, "move or remove the components of this page first")
	case errors.Is(err, store.ErrStatusComponentUsed):
		writeError(w, http.StatusConflict, "a component is already on another page")
	default:
		rt.internalError(w, context, err)
	}
}

func (rt *Router) handleListStatusPages(w http.ResponseWriter, r *http.Request) {
	if !rt.statusPageReady(w) {
		return
	}
	pages, err := rt.statusPage.ListStatusPages(r.Context())
	if err != nil {
		rt.internalError(w, "api: list status pages failed", err)
		return
	}
	out, err := rt.statusSubPageResources(r.Context(), pages)
	if err != nil {
		rt.internalError(w, "api: list status pages: components failed", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) handleCreateStatusPage(w http.ResponseWriter, r *http.Request) {
	rt.saveStatusSubPage(w, r, "")
}

func (rt *Router) handleUpdateStatusPage(w http.ResponseWriter, r *http.Request) {
	rt.saveStatusSubPage(w, r, r.PathValue("id"))
}

// saveStatusSubPage creates a page when id is empty, else updates it.
func (rt *Router) saveStatusSubPage(w http.ResponseWriter, r *http.Request, id string) {
	if !rt.statusPageReady(w) {
		return
	}
	req, ok := decodeJSON[statusSubPageRequest](w, r, 1<<16)
	if !ok {
		return
	}
	if msg := validateStatusBrandingPatch(r.Context(), req.Accent, req.LogoURL, req.About, req.Website); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	rt.statusHost.saveMu.Lock()
	defer rt.statusHost.saveMu.Unlock()

	status := http.StatusOK
	next := store.StatusSubPage{StatusPageSettings: store.StatusPageSettings{PoweredBy: true}}
	if id == "" {
		status = http.StatusCreated
		existing, err := rt.statusPage.ListStatusPages(r.Context())
		if err != nil {
			rt.internalError(w, "api: create status page: list failed", err)
			return
		}
		if limit := rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyStatusPagesMax); len(existing) >= limit {
			writeError(w, http.StatusBadRequest, "too many status pages: at most "+strconv.Itoa(limit))
			return
		}
		if next.ID, err = store.NewStatusID("sp_"); err != nil {
			rt.internalError(w, "api: create status page: mint id failed", err)
			return
		}
	} else {
		var err error
		if next, err = rt.statusPage.GetStatusPage(r.Context(), id); err != nil {
			rt.statusSubPageError(w, "api: update status page: load failed", err)
			return
		}
	}
	setIf(&next.Slug, req.Slug)
	setIf(&next.Enabled, req.Enabled)
	setIf(&next.Title, req.Title)
	setIf(&next.Description, req.Description)
	setIf(&next.Accent, req.Accent)
	setIf(&next.LogoURL, req.LogoURL)
	setIf(&next.About, req.About)
	setIf(&next.Website, req.Website)
	setIf(&next.NoIndex, req.NoIndex)
	setIf(&next.PoweredBy, req.PoweredBy)
	next.Title, next.Description = strings.TrimSpace(next.Title), strings.TrimSpace(next.Description)
	switch {
	case !statusSlugRe.MatchString(next.Slug):
		writeError(w, http.StatusBadRequest, "slug must be 1 to 40 lowercase letters, digits or inner dashes")
		return
	case len(next.Title) > maxStatusTitle:
		writeError(w, http.StatusBadRequest, "title is too long")
		return
	case len(next.Description) > 500:
		writeError(w, http.StatusBadRequest, "description is too long")
		return
	}
	if !rt.applyStatusPassword(w, &next.PasswordHash, req.Password) {
		return
	}
	if err := rt.statusPage.SaveStatusPage(r.Context(), next); err != nil {
		rt.statusSubPageError(w, "api: save status page failed", err)
		return
	}
	rt.statusView.Invalidate()
	rt.writeStatusSubPage(w, r, status, next.ID)
}

func (rt *Router) handleDeleteStatusPage(w http.ResponseWriter, r *http.Request) {
	if !rt.statusPageReady(w) {
		return
	}
	// The update path upserts, so a save loaded before this delete must finish first.
	rt.statusHost.saveMu.Lock()
	defer rt.statusHost.saveMu.Unlock()
	if err := rt.statusPage.DeleteStatusPage(r.Context(), r.PathValue("id")); err != nil {
		rt.statusSubPageError(w, "api: delete status page failed", err)
		return
	}
	rt.statusView.Invalidate()
	w.WriteHeader(http.StatusNoContent)
}

func (rt *Router) handleSetStatusPageComponents(w http.ResponseWriter, r *http.Request) {
	if !rt.statusPageReady(w) {
		return
	}
	req, ok := decodeJSON[statusSubPageComponentsRequest](w, r, 1<<16)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if err := rt.statusPage.SetStatusPageComponents(r.Context(), id, req.ComponentIDs); err != nil {
		rt.statusSubPageError(w, "api: set status page components failed", err)
		return
	}
	rt.statusView.Invalidate()
	rt.writeStatusSubPage(w, r, http.StatusOK, id)
}

// onStatusPage reports whether an incident or component may reach a page's
// webhooks. An unknown owner refuses.
func (rt *Router) onStatusPage(ctx context.Context, pageID string, componentIDs []string) bool {
	owner, err := rt.statusPage.StatusComponentPages(ctx)
	if err != nil {
		rt.logger.Error("api: status page: read component pages failed", "error", err.Error())
		return false
	}
	return statuspage.IncidentOnPage(pageID, owner, componentIDs)
}

// onDefaultStatusPage is onStatusPage for the default page, which shows what no extra page owns.
func (rt *Router) onDefaultStatusPage(ctx context.Context, componentIDs []string) bool {
	return rt.onStatusPage(ctx, statuspage.DefaultPageID, componentIDs)
}
