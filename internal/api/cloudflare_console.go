package api

import (
	"errors"
	"net/http"

	"github.com/glincker/levelrail/internal/cloudflarehub"
)

// cloudflareConsoleBase overrides the Cloudflare API root; only tests set it.
var cloudflareConsoleBase string

// cloudflareConsole returns a client on the stored hub token, or writes the error answer.
func (rt *Router) cloudflareConsole(w http.ResponseWriter, r *http.Request, feature string) (*cloudflarehub.Console, bool) {
	// ref: 1661684c4064
	hub, ok := rt.cloudflareHubOr501(w)
	if !ok {
		return nil, false
	}
	tok, err := hub.TokenFor(r.Context(), feature)
	if err != nil {
		rt.internalError(w, "api: cloudflare console token", err)
		return nil, false
	}
	if tok == "" {
		writeError(w, http.StatusNotFound, cloudflarehub.ErrNotConnected.Error()+" or the token cannot use "+feature)
		return nil, false
	}
	c := cloudflarehub.NewConsole(tok)
	if cloudflareConsoleBase != "" {
		c = c.WithBase(cloudflareConsoleBase)
	}
	return c, true
}

// cloudflareConsoleError maps console errors to answers; the token never reaches a message.
func (rt *Router) cloudflareConsoleError(w http.ResponseWriter, msg string, err error) {
	var forbidden *cloudflarehub.ForbiddenError
	var apiErr *cloudflarehub.APIError
	switch {
	case errors.As(err, &forbidden):
		writeError(w, http.StatusForbidden, forbidden.Error())
	case errors.Is(err, cloudflarehub.ErrNotManaged):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, cloudflarehub.ErrInvalidSetting):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, cloudflarehub.ErrNotFound), errors.Is(err, cloudflarehub.ErrNotConnected):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, cloudflarehub.ErrRateLimited):
		writeError(w, http.StatusTooManyRequests, err.Error())
	case errors.As(err, &apiErr) && rejectedInput(apiErr):
		writeError(w, http.StatusBadRequest, apiErr.Error())
	case errors.As(err, &apiErr):
		writeError(w, http.StatusBadGateway, apiErr.Error())
	case errors.Is(err, cloudflarehub.ErrUnreachable):
		writeError(w, http.StatusBadGateway, "cloudflare could not be reached, try again later")
	default:
		rt.cloudflareHubError(w, msg, err)
	}
}

// rejectedInput is Cloudflare refusing what the caller sent, not Cloudflare failing.
func rejectedInput(err *cloudflarehub.APIError) bool {
	return err.Status == http.StatusBadRequest || err.Status == http.StatusUnprocessableEntity
}

// wantsDryRun reads ?dry_run=true or the body flag.
func wantsDryRun(r *http.Request, body bool) bool {
	return body || r.URL.Query().Get("dry_run") == "true"
}

type cloudflareZonesResponse struct {
	Zones []cloudflarehub.Zone `json:"zones"`
}

func (rt *Router) handleListCloudflareZones(w http.ResponseWriter, r *http.Request) {
	c, ok := rt.cloudflareConsole(w, r, cloudflarehub.FeatureZones)
	if !ok {
		return
	}
	zones, err := rt.cloudflareZoneSource(r.Context(), c).List(r.Context())
	if err != nil {
		rt.cloudflareConsoleError(w, "api: list cloudflare zones", err)
		return
	}
	rows := make([]cloudflarehub.Zone, len(zones))
	for i, z := range zones {
		z.Favicon = faviconCached(z.Name)
		rows[i] = z
	}
	writeJSON(w, http.StatusOK, cloudflareZonesResponse{Zones: rows})
}

func (rt *Router) handleGetCloudflareZone(w http.ResponseWriter, r *http.Request) {
	c, ok := rt.cloudflareConsole(w, r, cloudflarehub.FeatureZones)
	if !ok {
		return
	}
	z, err := rt.cloudflareZoneSource(r.Context(), c).Get(r.Context(), r.PathValue("zone"))
	if err != nil {
		rt.cloudflareConsoleError(w, "api: get cloudflare zone", err)
		return
	}
	writeJSON(w, http.StatusOK, z)
}

// hubProviderCloudflare scopes hub step-up grants for Cloudflare writes.
const hubProviderCloudflare = "cloudflare"

type cloudflareZoneSettingsRequest struct {
	cloudflarehub.ZoneSettingsPatch
	DryRun bool `json:"dry_run"`
}

func (rt *Router) handlePatchCloudflareZoneSettings(w http.ResponseWriter, r *http.Request) {
	c, ok := rt.cloudflareConsole(w, r, cloudflarehub.FeatureZones)
	if !ok {
		return
	}
	req, ok := decodeJSON[cloudflareZoneSettingsRequest](w, r, 1<<14)
	if !ok {
		return
	}
	plan, err := c.PlanZoneSettings(r.Context(), r.PathValue("zone"), req.ZoneSettingsPatch)
	if err != nil {
		rt.cloudflareConsoleError(w, "api: plan cloudflare zone settings", err)
		return
	}
	dryRun := wantsDryRun(r, req.DryRun)
	if !dryRun && !rt.requireHubStepUp(w, r, hubProviderCloudflare, plan.Critical, plan.Reason) {
		return
	}
	out, err := c.ApplyZoneSettings(r.Context(), plan, dryRun)
	if err != nil {
		rt.cloudflareConsoleError(w, "api: patch cloudflare zone settings", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
