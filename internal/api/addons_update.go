package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/addons"
	"github.com/glincker/levelrail/internal/store"
)

// AuditActionAddonAutoUpdate records one unattended update pass that changed or refused something.
const AuditActionAddonAutoUpdate = "addon.auto_update"

// addonsUpdatePoll is how often the worker checks whether a pass is due, so a setting change applies without a restart.
const addonsUpdatePoll = time.Minute

// handleAddonsInstallFile serves POST /api/v1/addons/install-file. The body is a signed .pack.json; it is checked
// against the publisher keys of the cached verified index exactly like an online install.
func (rt *Router) handleAddonsInstallFile(w http.ResponseWriter, r *http.Request) {
	st, on, err := rt.addonStore(r)
	if !on {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		rt.internalError(w, "addons store", err)
		return
	}
	cfg := rt.runtimeSettings.ReadAddonsLimits(r.Context())
	lim := addonLimits(cfg)
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, cfg.MaxPackBytes))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "the pack file is larger than addons.max_pack_mb")
			return
		}
		writeError(w, http.StatusBadRequest, "could not read the pack file")
		return
	}
	idx, err := rt.addonClient().Cached(addons.Roots(addons.PinnedRoots(), cfg.TrustedRoots), lim)
	if err != nil {
		rt.writeAddonError(w, r, "install-file", err)
		return
	}
	allowDowngrade := r.URL.Query().Get("allow_downgrade") == "true"
	in, signer, err := addons.InstallFile(st, data, addons.KeysFromIndex(idx), &idx, lim, allowDowngrade)
	if err != nil {
		rt.writeAddonError(w, r, "install-file", err)
		return
	}
	rt.auditImageRetention(r, AuditActionAddonInstall, "", map[string]any{
		"id": in.ID, "kind": in.Kind, "version": in.Version, "manifest_sha256": in.ManifestSHA256, "source": "file",
		"key_id": signer.KeyID, "publisher": signer.Publisher, "allow_downgrade": allowDowngrade,
	})
	writeJSON(w, http.StatusCreated, in)
}

// RunAddonsAutoUpdater runs data pack update passes until ctx ends. Each pass is gated by the live
// addons.enabled and addons.auto_update_data_packs settings and spaced by addons.update_interval_hours.
func (rt *Router) RunAddonsAutoUpdater(ctx context.Context) error {
	var last time.Time
	ticker := time.NewTicker(addonsUpdatePoll)
	defer ticker.Stop()
	for {
		cfg := rt.runtimeSettings.ReadAddonsLimits(ctx)
		if cfg.Enabled && cfg.AutoUpdate && cfg.IndexURL != "" && (last.IsZero() || time.Since(last) >= cfg.UpdateEvery) {
			last = time.Now()
			rt.addonsAutoUpdateOnce(ctx)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

// addonsAutoUpdateOnce does one pass when the settings allow it and reports whether it ran.
func (rt *Router) addonsAutoUpdateOnce(ctx context.Context) bool {
	cfg := rt.runtimeSettings.ReadAddonsLimits(ctx)
	if !cfg.Enabled || !cfg.AutoUpdate || cfg.IndexURL == "" {
		return false
	}
	st, on, err := rt.addonStoreCtx(ctx)
	if err != nil || !on {
		if err != nil {
			rt.logger.Warn("api: add-on auto update: store unavailable", slog.String("error", err.Error()))
		}
		return false
	}
	res, err := rt.addonClient().AutoUpdate(ctx, st, cfg.IndexURL, addons.Roots(addons.PinnedRoots(), cfg.TrustedRoots), addonLimits(cfg))
	for _, sw := range res.Swept {
		rt.auditAddonSystem(ctx, AuditActionAddonRevoked, map[string]any{"id": sw.ID, "kind": sw.Kind, "removed": sw.Removed, "version": sw.Version})
	}
	detail := map[string]any{"sequence": res.Sequence, "swept": len(res.Swept)}
	updated := make([]map[string]string, 0, len(res.Updated))
	for _, u := range res.Updated {
		updated = append(updated, map[string]string{"id": u.ID, "kind": u.Kind, "from": u.From, "to": u.To})
	}
	detail["updated"] = updated
	if len(res.Failed) > 0 {
		failed := map[string]string{}
		for id, e := range res.Failed {
			failed[id] = e.Error()
		}
		detail["failed"] = failed
	}
	if err != nil {
		detail["error"] = err.Error()
	}
	if err != nil || len(res.Updated) > 0 || len(res.Swept) > 0 || len(res.Failed) > 0 {
		rt.auditAddonSystem(ctx, AuditActionAddonAutoUpdate, detail)
	}
	return true
}

func (rt *Router) auditAddonSystem(ctx context.Context, action string, detail map[string]any) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: add-on audit id failed", slog.String("error", err.Error()))
		return
	}
	body, _ := json.Marshal(detail)
	entry := store.AuditEntry{
		ID: id, ActorType: auditActorSystem, ActorID: "addons-auto-update", ActorName: "add-on auto update",
		Ability: AbilityRoot, Method: auditMethodEvent, Path: "/api/v1/addons/auto-update", StatusCode: http.StatusOK,
		CreatedAt: store.FormatAuditTime(time.Now()), Action: action, Detail: string(body),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(ctx), entry); err != nil {
		rt.logger.Warn("api: add-on audit save failed", slog.String("error", err.Error()))
	}
}
