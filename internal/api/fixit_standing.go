package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/fixit"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	fixitStandingInterval    = time.Minute
	fixitStandingActor       = "system:fixit"
	fixitStandingAuditAction = "fixit.auto_apply"
	fixitStandingPath        = "/api/v1/fixes/standing"
)

type fixitStandingStore interface {
	GetFixitStanding(ctx context.Context, fixID string) (store.FixitStanding, error)
	ListFixitStanding(ctx context.Context) ([]store.FixitStanding, error)
	SetFixitStandingEnabled(ctx context.Context, fixID string, enabled bool, actor string, now time.Time) error
	SaveFixitStandingRun(ctx context.Context, s store.FixitStanding) error
}

func (rt *Router) fixitStandingStore() fixitStandingStore {
	// ref: c2917ae82970
	if s, ok := rt.fixit.store.(fixitStandingStore); ok {
		return s
	}
	return nil
}

func (rt *Router) fixitStandingLimits(ctx context.Context) fixit.StandingLimits {
	return fixit.StandingLimits{
		MaxTargets: rt.runtimeSettings.Limit(ctx, runtimesettings.KeyFixitAutoMaxTargets),
		MaxBytes:   int64(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyFixitAutoMaxReclaimGB)) << 30,
	}
}

// StartFixitStanding ticks until ctx is done; a tick does nothing while no fix is approved.
func (rt *Router) StartFixitStanding(ctx context.Context) {
	footprint.Schedule(ctx, "fix-it standing approvals", fixitStandingInterval, rt.logger, func(ctx context.Context) error {
		return rt.fixitStandingTick(ctx, time.Now())
	})
}

// fixitStandingTick applies at most one approved fix.
func (rt *Router) fixitStandingTick(ctx context.Context, now time.Time) error {
	s := rt.fixitStandingStore()
	if s == nil || rt.runtimeSettings == nil || rt.emergencyLockedNow(ctx) {
		return nil
	}
	rows, err := s.ListFixitStanding(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if !row.Enabled || row.Status == store.FixitStandingStopped {
			continue
		}
		applied, err := rt.fixitStandingRun(ctx, s, row, now)
		if err != nil {
			rt.logger.Warn("api: standing fix failed", slog.String("fix", row.FixID), slog.String("error", err.Error()))
		}
		if applied {
			return nil
		}
	}
	return nil
}

// fixitStandingRun records the intent before the change, so a restart in between stops the fix.
func (rt *Router) fixitStandingRun(ctx context.Context, s fixitStandingStore, row store.FixitStanding, now time.Time) (bool, error) {
	save := func(status, message string) error {
		changed := row.Status != status || row.Message != message
		row.Status, row.Message = status, message
		if !changed {
			return nil
		}
		return s.SaveFixitStandingRun(ctx, row)
	}
	if row.Status == store.FixitStandingApplying {
		err := save(store.FixitStandingStopped, "the control plane restarted before the check could be run again")
		rt.fixitStandingAudit(ctx, row, http.StatusInternalServerError)
		return false, err
	}
	ctx = context.WithValue(ctx, fixitActorKey{}, fixitActor{typ: "system", id: fixitStandingActor, name: "fix-it"})
	began := false
	res, err := rt.fixitEngine().ApplyStanding(ctx, row.FixID, fixitStandingActor, rt.fixitStandingLimits(ctx), func(fixit.View) error {
		began = true
		row.AppliedAt = now
		return save(store.FixitStandingApplying, "")
	})
	switch {
	case errors.Is(err, fixit.ErrStandingWait):
		// A refusal is over once the check passes again.
		if row.Status == store.FixitStandingRefused && !res.View.Failing {
			return false, save("", "")
		}
		return false, nil
	case errors.Is(err, fixit.ErrStandingRefused):
		return false, save(store.FixitStandingRefused, err.Error())
	case errors.Is(err, fixit.ErrUnknownFix):
		return false, nil
	case err != nil && !began:
		return false, err
	}
	status, saveStatus, message := http.StatusOK, store.FixitStandingApplied, ""
	switch {
	case err != nil:
		status, saveStatus, message = http.StatusInternalServerError, store.FixitStandingStopped, err.Error()
	case res.Outcome != fixit.OutcomeFixed:
		status, saveStatus, message = http.StatusInternalServerError, store.FixitStandingStopped, res.Detail
	}
	serr := save(saveStatus, message)
	rt.fixitStandingAudit(ctx, row, status)
	return true, errors.Join(err, serr)
}

// fixitStandingAudit marks the apply as automatic; a failure is logged, the change already happened.
func (rt *Router) fixitStandingAudit(ctx context.Context, row store.FixitStanding, status int) {
	rt.logger.Info("api: fix applied automatically", slog.String("fix", row.FixID), slog.String("status", row.Status))
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err == nil {
		detail, _ := json.Marshal(map[string]any{"automatic": true, "fix_id": row.FixID, "status": row.Status, "message": row.Message})
		err = rt.auditLog.SaveAuditEntry(ctx, store.AuditEntry{
			ID: id, ActorType: "system", ActorID: fixitStandingActor, ActorName: "fix-it", Ability: AbilityRoot,
			Method: auditMethodEvent, Path: fixitStandingPath, StatusCode: status, Action: fixitStandingAuditAction,
			Detail: string(detail), ClientKind: "system", CreatedAt: store.FormatAuditTime(time.Now()),
		})
	}
	if err != nil {
		rt.logger.Error("api: save standing fix audit entry", slog.String("fix", row.FixID), slog.String("error", err.Error()))
	}
}

type fixitStandingResource struct {
	FixID     string `json:"fix_id"`
	Title     string `json:"title"`
	Enabled   bool   `json:"enabled"`
	Status    string `json:"status,omitempty"`
	Message   string `json:"message,omitempty"`
	AppliedAt string `json:"applied_at,omitempty"`
	UpdatedBy string `json:"updated_by,omitempty"`
}

type fixitStandingRequest struct {
	FixID   string `json:"fix_id"`
	Enabled *bool  `json:"enabled"`
}

func fixitStandingView(f fixit.Fix, s store.FixitStanding) fixitStandingResource {
	out := fixitStandingResource{FixID: f.ID, Title: f.Title, Enabled: s.Enabled, Status: s.Status, Message: s.Message, UpdatedBy: s.UpdatedBy}
	if !s.AppliedAt.IsZero() {
		out.AppliedAt = s.AppliedAt.UTC().Format(time.RFC3339)
	}
	return out
}

// handleListFixStanding lists which safe fixes may apply without a click.
func (rt *Router) handleListFixStanding(w http.ResponseWriter, r *http.Request) {
	if !rt.fixitReady(w) {
		return
	}
	s := rt.fixitStandingStore()
	if s == nil {
		writeError(w, http.StatusNotImplemented, "standing approval storage is not configured")
		return
	}
	rows, err := s.ListFixitStanding(r.Context())
	if err != nil {
		rt.internalError(w, "api: list standing fixes failed", err)
		return
	}
	byID := map[string]store.FixitStanding{}
	for _, row := range rows {
		byID[row.FixID] = row
	}
	out := []fixitStandingResource{}
	for _, f := range rt.fixitEngine().StandingFixes() {
		out = append(out, fixitStandingView(f, byID[f.ID]))
	}
	writeJSON(w, http.StatusOK, map[string]any{"fixes": out})
}

// handleSetFixStanding turns standing approval for one safe fix on or off.
func (rt *Router) handleSetFixStanding(w http.ResponseWriter, r *http.Request) {
	if !rt.fixitReady(w) {
		return
	}
	s := rt.fixitStandingStore()
	if s == nil {
		writeError(w, http.StatusNotImplemented, "standing approval storage is not configured")
		return
	}
	var req fixitStandingRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req); err != nil || req.Enabled == nil || req.FixID == "" {
		writeError(w, http.StatusBadRequest, "fix_id and enabled are required")
		return
	}
	var found *fixit.Fix
	for _, f := range rt.fixitEngine().StandingFixes() {
		if f.ID == req.FixID {
			found = &f
			break
		}
	}
	if found == nil {
		writeError(w, http.StatusBadRequest, "only safe fixes that need no choice can run without a click")
		return
	}
	_, _, actor, _ := rt.currentActor(r)
	if err := s.SetFixitStandingEnabled(r.Context(), req.FixID, *req.Enabled, actor, time.Now()); err != nil {
		rt.internalError(w, "api: set standing fix failed", err)
		return
	}
	row, err := s.GetFixitStanding(r.Context(), req.FixID)
	if err != nil {
		rt.internalError(w, "api: read standing fix failed", err)
		return
	}
	writeJSON(w, http.StatusOK, fixitStandingView(*found, row))
}

// fixitStandingAttentionItems reports approved fixes that stopped or were refused.
func (rt *Router) fixitStandingAttentionItems(r *http.Request, abilities []string) []attention.Item {
	s := rt.fixitStandingStore()
	if s == nil || !hasAbility(abilities, AbilityRoot) {
		return nil
	}
	rows, err := s.ListFixitStanding(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: list standing fixes failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, row := range rows {
		if !row.Enabled || (row.Status != store.FixitStandingStopped && row.Status != store.FixitStandingRefused) {
			continue
		}
		items = append(items, feedItem(attention.Warning, attention.KindFixStandingStopped, row.FixID,
			"automatic fix "+row.FixID+" did not finish: "+row.Message,
			map[string]string{"fix": row.FixID, "status": row.Status}))
	}
	return items
}
