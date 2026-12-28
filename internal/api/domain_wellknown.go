package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/standalone"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/wellknown"
)

// DomainWellKnownStore holds the security.txt and app link files of app domains.
type DomainWellKnownStore interface {
	ListWellKnownFiles(ctx context.Context, app, domain string) ([]store.WellKnownFile, error)
	SetWellKnownFile(ctx context.Context, f store.WellKnownFile) error
	DeleteWellKnownFile(ctx context.Context, app, domain, kind string) error
}

type domainWellKnownFile struct {
	Kind      string     `json:"kind"`
	Content   string     `json:"content"`
	URL       string     `json:"url"`
	UpdatedAt time.Time  `json:"updated_at"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	Expired   bool       `json:"expired,omitempty"`
}

type domainWellKnownResource struct {
	Domain   string                `json:"domain"`
	MaxBytes int                   `json:"max_bytes"`
	Files    []domainWellKnownFile `json:"files"`
}

type setDomainWellKnownRequest struct {
	Content string `json:"content"`
}

// wellKnownTarget resolves {name}/{domain}; standalone routes have no app to serve for.
func (rt *Router) wellKnownTarget(w http.ResponseWriter, r *http.Request) (app, domain string, ok bool) {
	// ref: 1d9cb346dd85
	app = r.PathValue("name")
	if app == standalone.Scope {
		writeError(w, http.StatusBadRequest, "domain files need an app domain")
		return "", "", false
	}
	domain, ok = rt.requireOwnedDomain(w, r)
	return app, domain, ok
}

func (rt *Router) wellKnownMaxBytes(ctx context.Context) int {
	return rt.runtimeSettings.Limit(ctx, runtimesettings.KeyWellKnownMaxBytes)
}

func (rt *Router) writeDomainWellKnown(w http.ResponseWriter, r *http.Request, app, domain string) {
	rows, err := rt.domainWellKnown.ListWellKnownFiles(r.Context(), app, domain)
	if err != nil {
		rt.internalError(w, "api: list domain well-known files failed", err, slog.String("domain", domain))
		return
	}
	res := domainWellKnownResource{Domain: domain, MaxBytes: rt.wellKnownMaxBytes(r.Context()), Files: make([]domainWellKnownFile, 0, len(rows))}
	now := time.Now()
	for _, row := range rows {
		paths := wellknown.Paths(row.Kind)
		if paths == nil {
			continue
		}
		f := domainWellKnownFile{Kind: row.Kind, Content: row.Content, URL: "https://" + domain + paths[0], UpdatedAt: row.UpdatedAt}
		if row.Kind == wellknown.KindSecurityTxt {
			if at, ok := wellknown.SecurityExpiry(row.Content); ok {
				f.ExpiresAt, f.Expired = &at, !at.After(now)
			}
		}
		res.Files = append(res.Files, f)
	}
	writeJSON(w, http.StatusOK, res)
}

// handleGetDomainWellKnown handles GET .../domains/{domain}/well-known.
func (rt *Router) handleGetDomainWellKnown(w http.ResponseWriter, r *http.Request) {
	app, domain, ok := rt.wellKnownTarget(w, r)
	if !ok {
		return
	}
	rt.writeDomainWellKnown(w, r, app, domain)
}

// handleSetDomainWellKnown handles PUT .../domains/{domain}/well-known/{kind}.
// The file is public once set, so it needs the admin tier, not deploy.
func (rt *Router) handleSetDomainWellKnown(w http.ResponseWriter, r *http.Request) {
	app, domain, ok := rt.wellKnownTarget(w, r)
	if !ok {
		return
	}
	kind := r.PathValue("kind")
	maxBytes := rt.wellKnownMaxBytes(r.Context())
	// JSON escaping can grow a byte to six.
	r.Body = http.MaxBytesReader(w, r.Body, int64(maxBytes)*6+1024)
	var req setDomainWellKnownRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body or file too large")
		return
	}
	now := time.Now()
	if err := wellknown.Validate(kind, req.Content, maxBytes, now); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	f := store.WellKnownFile{App: app, Domain: domain, Kind: kind, Content: req.Content, UpdatedAt: now}
	if err := rt.domainWellKnown.SetWellKnownFile(r.Context(), f); err != nil {
		rt.internalError(w, "api: set domain well-known file failed", err, slog.String("domain", domain))
		return
	}
	rt.writeDomainWellKnown(w, r, app, domain)
}

// handleDeleteDomainWellKnown handles DELETE .../domains/{domain}/well-known/{kind}.
func (rt *Router) handleDeleteDomainWellKnown(w http.ResponseWriter, r *http.Request) {
	app, domain, ok := rt.wellKnownTarget(w, r)
	if !ok {
		return
	}
	kind := r.PathValue("kind")
	if !wellknown.Valid(kind) {
		writeError(w, http.StatusBadRequest, "unknown file")
		return
	}
	if err := rt.domainWellKnown.DeleteWellKnownFile(r.Context(), app, domain, kind); err != nil {
		rt.internalError(w, "api: delete domain well-known file failed", err, slog.String("domain", domain))
		return
	}
	rt.writeDomainWellKnown(w, r, app, domain)
}
