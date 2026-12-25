package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// Every delete is announced before it is sent and answered after, so a crash in between stays visible.
const (
	auditActionStorageRemoveIntent  = "backup_target.storage_remove_intent"
	auditActionStorageRemoveOutcome = "backup_target.storage_remove_outcome"
)

var (
	errStorageCallerGone = errors.New("your permission to delete ended")
	errStorageNoAudit    = errors.New("the audit entry could not be saved, so nothing more was deleted")
)

type storageCleanRequest struct {
	Items    []string `json:"items"`
	PlanHash string   `json:"plan_hash"`
	// Confirm is the target's name, required to delete.
	Confirm string `json:"confirm"`
	DryRun  bool   `json:"dry_run"`
}

type storageCleanResponse struct {
	DryRun     bool                    `json:"dry_run"`
	PlanHash   string                  `json:"plan_hash"`
	Items      []backup.StorageItem    `json:"items"`
	Outcomes   []backup.StorageOutcome `json:"outcomes"`
	FreedBytes int64                   `json:"freed_bytes"`
}

// handleCleanStorageCheck removes chosen files that belong to no known backup.
// Only items from the last check can be named, and each is rechecked right before it is removed.
func (rt *Router) handleCleanStorageCheck(w http.ResponseWriter, r *http.Request) {
	// ref: f155522c827b
	target, records, ok := rt.storageCheckTarget(w, r)
	if !ok {
		return
	}
	var req storageCleanRequest
	if !decodeReq(w, r, &req) {
		return
	}
	limit := rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyBackupStorageCleanMaxItems)
	slices.Sort(req.Items)
	req.Items = slices.Compact(req.Items)
	if len(req.Items) == 0 || len(req.Items) > limit {
		writeError(w, http.StatusBadRequest, "name between 1 and the cleanup item limit of items")
		return
	}
	items, problem := rt.storageChecks.pick(target.ID, req.Items)
	if problem != "" {
		writeError(w, http.StatusConflict, problem)
		return
	}
	res := storageCleanResponse{
		DryRun: req.DryRun, PlanHash: backup.StoragePlanHash(target.ID, items), Items: items, Outcomes: []backup.StorageOutcome{},
	}
	if req.DryRun {
		writeJSON(w, http.StatusOK, res)
		return
	}
	if rt.refuseAgentStorageDelete(w, r) {
		return
	}
	if req.PlanHash != res.PlanHash {
		writeError(w, http.StatusConflict, "the items changed since they were shown, review the plan again")
		return
	}
	if req.Confirm != target.Name {
		writeError(w, http.StatusBadRequest, "type the target name to confirm the delete")
		return
	}
	provider, ok := rt.storageProvider(w, r, target.ID)
	if !ok {
		return
	}
	if !rt.storageChecks.claimCleanup(target.ID) {
		writeError(w, http.StatusConflict, "a check or cleanup of this target is already running")
		return
	}
	defer rt.storageChecks.releaseCleanup(target.ID)

	prot, err := provider.Protection(r.Context())
	if err != nil {
		rt.logger.Warn("api: storage cleanup: versioning unknown", slog.String("target_id", target.ID), slog.String("error", err.Error()))
	}
	// Read once, so the last outcome still names a caller who was revoked or left meanwhile.
	actor := rt.accessActor(r)
	stopped := false
	cleaner := backup.StorageCleaner{
		Provider: provider, Records: records, TargetID: target.ID,
		Limits: rt.storageLimits(r.Context()), Protection: prot, Now: time.Now(),
		// A long cleanup stops when the caller loses root part way or a delete cannot be put on record.
		BeforeDelete: func(_ context.Context, it backup.StorageItem) error {
			if !rt.stillRootCaller(r) {
				stopped = true
				return errStorageCallerGone
			}
			if err := rt.auditStorageRemove(r, actor, auditActionStorageRemoveIntent, http.StatusAccepted, target.ID, map[string]any{"object_key": it.Key, "class": it.Class, "bytes": it.Bytes}); err != nil {
				rt.logger.Error("api: storage cleanup stopped, audit save failed", slog.String("target_id", target.ID), slog.String("error", err.Error()))
				stopped = true
				return errStorageNoAudit
			}
			return nil
		},
	}
	var gone []string
	for _, it := range items {
		if stopped || r.Context().Err() != nil {
			break
		}
		out := cleaner.Remove(r.Context(), it)
		res.Outcomes = append(res.Outcomes, out)
		res.FreedBytes += out.FreedBytes
		if out.Status == backup.StorageRemoved || out.Status == backup.StorageHidden {
			gone = append(gone, out.ID)
		}
		if err := rt.auditStorageRemove(r, actor, auditActionStorageRemoveOutcome, storageOutcomeCode(out.Status), target.ID, map[string]any{
			"object_key": out.Key, "class": out.Class, "status": out.Status, "reason": out.Reason, "freed_bytes": out.FreedBytes,
		}); err != nil {
			rt.logger.Error("api: storage cleanup outcome audit failed", slog.String("target_id", target.ID), slog.String("object_key", out.Key), slog.String("status", out.Status), slog.String("error", err.Error()))
		}
	}
	rt.storageChecks.drop(target.ID, gone)
	writeJSON(w, http.StatusOK, res)
}

// Agents may preview a cleanup, never delete backup data.
func (rt *Router) refuseAgentStorageDelete(w http.ResponseWriter, r *http.Request) bool {
	agent, err := rt.callerAgentToken(r)
	if err == nil && agent == nil && !rt.callerIsAgent(r) {
		return false
	}
	writeError(w, http.StatusForbidden, "agent tokens cannot delete backup data, ask a person to run the cleanup")
	return true
}

// stillRootCaller reads the caller again, past the answers memoised when the request came in.
func (rt *Router) stillRootCaller(r *http.Request) bool {
	fresh := r.WithContext(authMemoBypass(r.Context()))
	_, _, abilities, err := rt.resolveCaller(fresh.Context(), fresh)
	return err == nil && hasAbility(abilities, AbilityRoot)
}

// pick returns the named items of the last check, or why the request cannot be honored.
func (s *storageCheckState) pick(targetID string, ids []string) ([]backup.StorageItem, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	run := s.runs[targetID]
	if run == nil || run.state != storageCheckDone || run.report == nil {
		return nil, "run a storage check of this target first"
	}
	byID := make(map[string]backup.StorageItem, len(run.report.Items))
	for _, it := range run.report.Items {
		byID[it.ID] = it
	}
	out := make([]backup.StorageItem, 0, len(ids))
	for _, id := range ids {
		it, ok := byID[id]
		if !ok || !it.Removable {
			return nil, "an item is not removable or is no longer in the last check, run the check again"
		}
		out = append(out, it)
	}
	return out, ""
}

func (s *storageCheckState) claimCleanup(targetID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	run := s.runs[targetID]
	if run == nil || run.state == storageCheckRunning || run.cleaning {
		return false
	}
	run.cleaning = true
	return true
}

func (s *storageCheckState) releaseCleanup(targetID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if run := s.runs[targetID]; run != nil {
		run.cleaning = false
	}
}

// drop replaces the report without the removed items, so a reader holding the old one is not changed.
func (s *storageCheckState) drop(targetID string, ids []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	run := s.runs[targetID]
	if run == nil || run.report == nil || len(ids) == 0 {
		return
	}
	next := *run.report
	next.Items = []backup.StorageItem{}
	for _, it := range run.report.Items {
		if !slices.Contains(ids, it.ID) {
			next.Items = append(next.Items, it)
		}
	}
	run.report = &next
}

func storageOutcomeCode(status string) int {
	switch status {
	case backup.StorageRemoved, backup.StorageHidden:
		return http.StatusOK
	case backup.StorageSkipped:
		return http.StatusConflict
	}
	return http.StatusBadGateway
}

func (rt *Router) auditStorageRemove(r *http.Request, a accessActor, action string, status int, targetID string, facts map[string]any) error {
	if rt.auditLog == nil {
		return errors.New("no audit log is configured")
	}
	entryID, err := store.NewAuditEntryID()
	if err != nil {
		return fmt.Errorf("audit entry id: %w", err)
	}
	facts["target_id"] = targetID
	detail, err := json.Marshal(facts)
	if err != nil {
		return fmt.Errorf("audit detail: %w", err)
	}
	entry := store.AuditEntry{
		ID: entryID, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityRoot, Method: r.Method, Path: r.URL.Path, StatusCode: status,
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action:     action, Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		return fmt.Errorf("save audit entry: %w", err)
	}
	return nil
}
