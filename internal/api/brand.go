package api

import (
	"context"
	"net/http"

	"github.com/glincker/levelrail/internal/brand"
	"github.com/glincker/levelrail/internal/store"
)

// BrandSettingsStore holds operator edits to the file brand. *store.DB satisfies it;
// a store without it serves the file brand and answers the settings routes with 501.
type BrandSettingsStore interface {
	GetBrandOverrides(ctx context.Context) (store.BrandOverrides, error)
	SetBrandOverrides(ctx context.Context, o store.BrandOverrides) error
}

func brandSettingsOf(s any) BrandSettingsStore {
	b, _ := s.(BrandSettingsStore)
	return b
}

// brandSettingsResource is the wire shape of GET and PUT /api/v1/settings/brand.
// Overrides is what is stored, Base is the brand file, Effective is what the dashboard shows.
type brandSettingsResource struct {
	Overrides brand.Overrides `json:"overrides"`
	Base      brand.Overrides `json:"base"`
	Effective brand.Overrides `json:"effective"`
}

// effectiveBrand is the file brand with stored edits applied; a read failure serves the file brand.
func (rt *Router) effectiveBrand(ctx context.Context) *brand.Brand {
	if rt.brandSettings == nil {
		return rt.brand
	}
	o, err := rt.brandSettings.GetBrandOverrides(ctx)
	if err != nil {
		rt.logger.Warn("api: load brand overrides failed", "error", err.Error())
		return rt.brand
	}
	return rt.brand.With(brand.Overrides(o))
}

func (rt *Router) brandSettingsView(o brand.Overrides) brandSettingsResource {
	return brandSettingsResource{Overrides: o, Base: rt.brand.Fields(), Effective: rt.brand.With(o).Fields()}
}

// handleBrand serves GET /api/v1/brand: the platform's brand indirection
// endpoint. The frontend hydrates a React context from this on boot
// instead of ever hardcoding a product name string. Public, no auth
// required.
func (rt *Router) handleBrand(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, rt.effectiveBrand(r.Context()))
}

// handleGetBrandSettings returns the editable brand settings and the inherited defaults.
func (rt *Router) handleGetBrandSettings(w http.ResponseWriter, r *http.Request) {
	if rt.brandSettings == nil {
		writeError(w, http.StatusNotImplemented, "brand settings are not configured on this control plane")
		return
	}
	o, err := rt.brandSettings.GetBrandOverrides(r.Context())
	if err != nil {
		rt.internalError(w, "api: get brand settings failed", err)
		return
	}
	writeJSON(w, http.StatusOK, rt.brandSettingsView(brand.Overrides(o)))
}

// handlePutBrandSettings saves the brand settings. Root only: it changes what every
// signed-out visitor sees. An empty field clears that edit and inherits the brand file again.
func (rt *Router) handlePutBrandSettings(w http.ResponseWriter, r *http.Request) {
	if rt.brandSettings == nil {
		writeError(w, http.StatusNotImplemented, "brand settings are not configured on this control plane")
		return
	}
	var req brand.Overrides
	if !decodeReq(w, r, &req) {
		return
	}
	o, err := req.Normalize()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := rt.brandSettings.SetBrandOverrides(r.Context(), store.BrandOverrides(o)); err != nil {
		rt.internalError(w, "api: set brand settings failed", err)
		return
	}
	writeJSON(w, http.StatusOK, rt.brandSettingsView(o))
}
