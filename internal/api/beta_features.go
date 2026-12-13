package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/profile"
	"github.com/glincker/levelrail/internal/store"
)

// Where a feature's on state comes from.
const (
	betaSourceEnv      = "env"
	betaSourceSettings = "setting"
	betaSourceOff      = "none"
)

type betaFeatureResource struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Summary         string `json:"summary"`
	Enabled         bool   `json:"enabled"`
	EnabledBy       string `json:"enabled_by"`
	Toggleable      bool   `json:"toggleable"`
	AppliesLive     bool   `json:"applies_live"`
	PendingRestart  bool   `json:"pending_restart"`
	RequiresRestart bool   `json:"requires_restart"`
	EnvHint         string `json:"env_hint"`
	DocsPath        string `json:"docs_path"`
	Maturity        string `json:"maturity"`
	// Locked is true when APP_EXPERIMENTAL turns it on, so Settings cannot turn it off.
	Locked bool `json:"locked"`
}

type betaFeatureRequest struct {
	Enabled *bool `json:"enabled"`
}

// BetaFeatureStore persists the Settings switches for beta features.
type BetaFeatureStore interface {
	ListBetaFeatures(ctx context.Context) (map[string]bool, error)
	SetBetaFeature(ctx context.Context, feature string, enabled bool, actor string, now time.Time) error
	ListDesiredServices(ctx context.Context) ([]store.DesiredService, error)
}

// LoadBetaFeatures applies stored Settings switches at startup; a feature never
// switched in Settings follows the active server profile or its default.
func LoadBetaFeatures(ctx context.Context, s BetaFeatureStore) error {
	stored, err := s.ListBetaFeatures(ctx)
	if err != nil {
		return fmt.Errorf("load beta features: %w", err)
	}
	if err := keepMailOn(ctx, s, stored); err != nil {
		return fmt.Errorf("load beta features: %w", err)
	}
	byProfile := profile.For(profile.Active()).Features
	for _, f := range experimental.All() {
		on, chosen := stored[string(f)]
		if !chosen {
			on = slices.Contains(byProfile, f) || (experimental.EnvSeedsOnly(f) && experimental.EnabledByEnv(f)) || experimental.DefaultOn(f)
		}
		experimental.ApplyAtBoot(f, on)
	}
	return nil
}

const (
	// mailBroadcastScanLimit matches how far back the mail queue looks.
	mailBroadcastScanLimit = 500
	mailUpgradeActor       = "upgrade"
	moxImageRepo           = "r.xmox.nl/mox"
	// mailUpgradeMarker records that the one time upgrade check has run; it is not a feature.
	mailUpgradeMarker = "mail_upgrade_checked"
)

func isMailServer(d store.DesiredService) bool {
	return d.TemplateID == mailTemplateID || strings.HasPrefix(d.Image, moxImageRepo+":") || strings.HasPrefix(d.Image, moxImageRepo+"@")
}

// keepMailOn leaves the mail module on for an install that already runs a mail server and never chose.
// Once, it also repairs an off switch saved while the env forced the module on, which then had no effect.
func keepMailOn(ctx context.Context, s BetaFeatureStore, stored map[string]bool) error {
	key := string(experimental.Mail)
	on, chosen := stored[key]
	_, checked := stored[mailUpgradeMarker]
	if !checked {
		if err := s.SetBetaFeature(ctx, mailUpgradeMarker, true, mailUpgradeActor, time.Now()); err != nil {
			return fmt.Errorf("record the mail upgrade check: %w", err)
		}
	}
	ignoredOff := !checked && chosen && !on && experimental.EnabledByEnv(experimental.Mail)
	if chosen && !ignoredOff {
		return nil
	}
	services, err := s.ListDesiredServices(ctx)
	if err != nil {
		return fmt.Errorf("look for a mail server: %w", err)
	}
	if !slices.ContainsFunc(services, isMailServer) {
		return nil
	}
	if err := s.SetBetaFeature(ctx, key, true, mailUpgradeActor, time.Now()); err != nil {
		return fmt.Errorf("keep the mail module on: %w", err)
	}
	stored[key] = true
	return nil
}

// pendingBroadcasts counts broadcasts the mail queue still has to send.
func (rt *Router) pendingBroadcasts(ctx context.Context) (int, error) {
	if rt.mail.db == nil {
		return 0, nil
	}
	list, err := rt.mail.db.ListMailBroadcasts(ctx, mailBroadcastScanLimit)
	if err != nil {
		return 0, fmt.Errorf("list broadcasts: %w", err)
	}
	n := 0
	for _, b := range list {
		if b.Status == store.MailBroadcastScheduled || b.Status == store.MailBroadcastSending {
			n++
		}
	}
	return n, nil
}

func betaFeatureState(f experimental.Feature) betaFeatureResource {
	info := experimental.Describe(f)
	out := betaFeatureResource{
		ID: string(f), Name: info.Name, Summary: info.Summary, Enabled: experimental.Enabled(f),
		EnabledBy: betaSourceOff, Toggleable: true, AppliesLive: experimental.Toggleable(f), PendingRestart: experimental.Pending(f), RequiresRestart: info.RestartRequired,
		EnvHint: experimental.EnvHint(f), DocsPath: info.DocsPath, Maturity: info.Maturity,
	}
	switch {
	case experimental.EnabledByEnv(f):
		out.EnabledBy, out.Locked = betaSourceEnv, true
	case out.Enabled:
		out.EnabledBy = betaSourceSettings
	}
	return out
}

// handleListBetaFeatures serves GET /api/v1/settings/beta-features, every gated feature.
func (rt *Router) handleListBetaFeatures(w http.ResponseWriter, _ *http.Request) {
	out := []betaFeatureResource{}
	for _, f := range experimental.All() {
		out = append(out, betaFeatureState(f))
	}
	writeJSON(w, http.StatusOK, out)
}

// handleSetBetaFeature serves PUT /api/v1/settings/beta-features/{feature}.
func (rt *Router) handleSetBetaFeature(w http.ResponseWriter, r *http.Request) {
	f := experimental.Feature(r.PathValue("feature"))
	if !slices.Contains(experimental.All(), f) {
		writeError(w, http.StatusNotFound, "no gated feature named "+string(f))
		return
	}
	var req betaFeatureRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Enabled == nil {
		writeError(w, http.StatusBadRequest, `body must be {"enabled": true} or {"enabled": false}`)
		return
	}
	s := rt.advisorStore()
	if s == nil {
		writeError(w, http.StatusNotImplemented, "beta feature storage is not configured")
		return
	}
	if f == experimental.Mail && !*req.Enabled {
		n, err := rt.pendingBroadcasts(r.Context())
		if err != nil {
			rt.internalError(w, "api: set beta feature: check broadcasts", err)
			return
		}
		if n > 0 {
			writeError(w, http.StatusConflict, fmt.Sprintf("%d broadcasts are still scheduled or sending; cancel them or let them finish before turning mail off", n))
			return
		}
	}
	actor := rt.eventActor(r)
	if err := s.SetBetaFeature(r.Context(), string(f), *req.Enabled, actor, time.Now()); err != nil {
		rt.internalError(w, "api: set beta feature", err, slog.String("feature", string(f)))
		return
	}
	experimental.SetRuntime(f, *req.Enabled)
	rt.syncMailQueue()
	rt.advisor.invalidate()
	rt.logger.Info("beta feature switched", slog.String("feature", string(f)), slog.Bool("enabled", *req.Enabled), slog.String("actor", actor))
	writeJSON(w, http.StatusOK, betaFeatureState(f))
}
