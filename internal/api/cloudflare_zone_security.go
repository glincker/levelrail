package api

import (
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/cloudflarehub"
)

const (
	cloudflareSecurityBodyLimit = 1 << 12
	cloudflareSecurityReason    = "weakens the transport security of a zone"
)

type cloudflareSecurityView struct {
	cloudflarehub.ZoneSecurity
	Sources map[string]string `json:"sources"`
}

type cloudflareSecurityRequest struct {
	SSL         *string `json:"ssl"`
	AlwaysHTTPS *bool   `json:"always_https"`
	MinTLS      *string `json:"min_tls"`
	HSTS        *struct {
		Enabled           *bool `json:"enabled"`
		MaxAge            *int  `json:"max_age"`
		IncludeSubdomains *bool `json:"include_subdomains"`
		Preload           *bool `json:"preload"`
	} `json:"hsts"`
	// Force moves to strict even when a proxied host has no valid origin certificate.
	Force  bool `json:"force"`
	DryRun bool `json:"dry_run"`
}

type cloudflareSecurityRow struct {
	Field   string `json:"field"`
	From    any    `json:"from"`
	To      any    `json:"to"`
	Weakens bool   `json:"weakens"`
}

type cloudflareSecurityPlan struct {
	Diff []cloudflareSecurityRow `json:"diff"`
	// Missing lists proxied hosts a move to strict would break.
	Missing  []string            `json:"missing"`
	Critical bool                `json:"critical"`
	StepUp   cloudflareDNSStepUp `json:"step_up"`
}

var cloudflareSecurityReads hubReadCache[cloudflarehub.ZoneSecurity]

// invalidate drops one cached read so the next GET sees the applied change.
func (c *hubReadCache[V]) invalidate(key string) {
	// ref: fb009e0ec014
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.m, key)
}

func securityCacheKey(zoneID string) string { return cloudflareConsoleBase + "|security|" + zoneID }

// merge fills the patch over cur and returns the target state plus the settings that really change.
func (q cloudflareSecurityRequest) merge(cur cloudflarehub.ZoneSecurity) (cloudflarehub.ZoneSecurity, cloudflarehub.SecurityPatch, []cloudflareSecurityRow) {
	next := cur
	var patch cloudflarehub.SecurityPatch
	var rows []cloudflareSecurityRow
	if q.SSL != nil && *q.SSL != cur.SSL {
		next.SSL, patch.SSL = *q.SSL, q.SSL
		rows = append(rows, cloudflareSecurityRow{"ssl", cur.SSL, *q.SSL, slices.Index(cloudflarehub.SSLModes, *q.SSL) < slices.Index(cloudflarehub.SSLModes, cur.SSL)})
	}
	if q.AlwaysHTTPS != nil && *q.AlwaysHTTPS != cur.AlwaysHTTPS {
		next.AlwaysHTTPS, patch.AlwaysHTTPS = *q.AlwaysHTTPS, q.AlwaysHTTPS
		rows = append(rows, cloudflareSecurityRow{"always_https", cur.AlwaysHTTPS, *q.AlwaysHTTPS, cur.AlwaysHTTPS && !*q.AlwaysHTTPS})
	}
	if q.MinTLS != nil && *q.MinTLS != cur.MinTLS {
		next.MinTLS, patch.MinTLS = *q.MinTLS, q.MinTLS
		rows = append(rows, cloudflareSecurityRow{"min_tls", cur.MinTLS, *q.MinTLS, slices.Index(cloudflarehub.MinTLSVersions, *q.MinTLS) < slices.Index(cloudflarehub.MinTLSVersions, cur.MinTLS)})
	}
	if q.HSTS != nil {
		h := cur.HSTS
		if q.HSTS.Enabled != nil {
			h.Enabled = *q.HSTS.Enabled
		}
		if q.HSTS.MaxAge != nil {
			h.MaxAge = *q.HSTS.MaxAge
		}
		if q.HSTS.IncludeSubdomains != nil {
			h.IncludeSubdomains = *q.HSTS.IncludeSubdomains
		}
		if q.HSTS.Preload != nil {
			h.Preload = *q.HSTS.Preload
		}
		if h != cur.HSTS {
			next.HSTS, patch.HSTS = h, &h
			c := cur.HSTS
			if h.Enabled != c.Enabled {
				rows = append(rows, cloudflareSecurityRow{"hsts.enabled", c.Enabled, h.Enabled, c.Enabled && !h.Enabled})
			}
			if h.MaxAge != c.MaxAge {
				rows = append(rows, cloudflareSecurityRow{"hsts.max_age", c.MaxAge, h.MaxAge, h.MaxAge < c.MaxAge})
			}
			if h.IncludeSubdomains != c.IncludeSubdomains {
				rows = append(rows, cloudflareSecurityRow{"hsts.include_subdomains", c.IncludeSubdomains, h.IncludeSubdomains, c.IncludeSubdomains && !h.IncludeSubdomains})
			}
			if h.Preload != c.Preload {
				rows = append(rows, cloudflareSecurityRow{"hsts.preload", c.Preload, h.Preload, c.Preload && !h.Preload})
			}
		}
	}
	return next, patch, rows
}

func (q cloudflareSecurityRequest) valid() bool {
	if q.SSL != nil && !slices.Contains(cloudflarehub.SSLModes, *q.SSL) {
		return false
	}
	if q.MinTLS != nil && !slices.Contains(cloudflarehub.MinTLSVersions, *q.MinTLS) {
		return false
	}
	return q.HSTS == nil || q.HSTS.MaxAge == nil || *q.HSTS.MaxAge >= 0
}

func (rt *Router) securityConsole(w http.ResponseWriter, r *http.Request) (*cloudflarehub.Console, string, bool) {
	zoneID, ok := cacheZoneID(w, r)
	if !ok {
		return nil, "", false
	}
	c, ok := rt.cloudflareConsole(w, r, cloudflarehub.FeatureSSL)
	return c, zoneID, ok
}

func (rt *Router) handleGetCloudflareSecurity(w http.ResponseWriter, r *http.Request) {
	c, zoneID, ok := rt.securityConsole(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	cur, err := cloudflareSecurityReads.load(securityCacheKey(zoneID), rt.workersReadCacheTTL(ctx), rt.hubReadCacheMax(ctx), func() (cloudflarehub.ZoneSecurity, error) {
		return c.ZoneSecurity(ctx, zoneID)
	})
	if err != nil {
		rt.cloudflareConsoleError(w, "api: cloudflare zone security: read", err)
		return
	}
	writeJSON(w, http.StatusOK, cloudflareSecurityView{ZoneSecurity: cur, Sources: map[string]string{"cloudflare": "ok"}})
}

func (rt *Router) handlePutCloudflareSecurity(w http.ResponseWriter, r *http.Request) {
	c, zoneID, ok := rt.securityConsole(w, r)
	if !ok {
		return
	}
	req, ok := decodeJSON[cloudflareSecurityRequest](w, r, cloudflareSecurityBodyLimit)
	if !ok {
		return
	}
	if !req.valid() {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_request", "ssl, min_tls or hsts.max_age is not a valid value")
		return
	}
	cur, err := c.ZoneSecurity(r.Context(), zoneID)
	if err != nil {
		rt.cloudflareConsoleError(w, "api: cloudflare zone security: read", err)
		return
	}
	next, patch, rows := req.merge(cur)
	critical, reason := slices.ContainsFunc(rows, func(x cloudflareSecurityRow) bool { return x.Weakens }), cloudflareSecurityReason
	missing := []string{}
	if patch.SSL != nil && *patch.SSL == "strict" {
		if _, missing, err = rt.proxiedHostsWithoutOrigin(r.Context(), c, zoneID, time.Now().UTC()); err != nil {
			rt.cloudflareConsoleError(w, "api: cloudflare zone security: check origin certificates", err)
			return
		}
		if !critical {
			critical, reason = true, cloudflareSSLModeReason
		}
	}
	if rows == nil {
		rows = []cloudflareSecurityRow{}
	}
	if wantsDryRun(r, req.DryRun) {
		plan := cloudflareSecurityPlan{Diff: rows, Missing: missing, Critical: critical}
		if critical {
			plan.StepUp = cloudflareDNSStepUp{Required: true, Reason: reason}
		}
		writeJSON(w, http.StatusOK, plan)
		return
	}
	if len(missing) > 0 && !req.Force {
		writeOriginNotReady(w, missing)
		return
	}
	if !rt.requireHubStepUp(w, r, hubProviderCloudflare, critical, reason) {
		return
	}
	fields := make([]string, 0, len(rows))
	for _, x := range rows {
		fields = append(fields, x.Field)
	}
	err = c.ApplyZoneSecurity(r.Context(), zoneID, patch)
	cloudflareSecurityReads.invalidate(securityCacheKey(zoneID))
	detail := map[string]any{"zone": zoneID, "fields": fields, "critical": critical, "forced": req.Force && len(missing) > 0}
	if err != nil {
		detail["failed"] = true
	}
	rt.auditCloud(r, "cloudflare.zone.security.update", detail)
	if err != nil {
		rt.cloudflareConsoleError(w, "api: cloudflare zone security: apply", err)
		return
	}
	writeJSON(w, http.StatusOK, cloudflareSecurityView{ZoneSecurity: next, Sources: map[string]string{"cloudflare": "ok"}})
}
