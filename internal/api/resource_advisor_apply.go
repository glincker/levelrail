package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/resourceadvisor"
	"github.com/glincker/levelrail/internal/store"
)

type advisorApplyRequest struct {
	Confirm bool `json:"confirm"`
	// Value is the previewed target; a confirm is refused when it has moved since.
	Value *int64 `json:"value,omitempty"`
}

// advisorSettings is the slice of a resource an advisor action changes.
type advisorSettings struct {
	MemoryBytes      int64 `json:"memory_bytes"`
	NanoCPUs         int64 `json:"nano_cpus"`
	SleepIdleMinutes int   `json:"sleep_idle_minutes,omitempty"`
}

type advisorApplyResponse struct {
	FindingID       string                  `json:"finding_id"`
	Resource        resourceadvisor.Ref     `json:"resource"`
	Action          *resourceadvisor.Action `json:"action"`
	Before          advisorSettings         `json:"before"`
	After           advisorSettings         `json:"after"`
	ConfirmRequired bool                    `json:"confirm_required"`
	Applied         bool                    `json:"applied"`
	AppliedLive     bool                    `json:"applied_live"`
}

var errAdvisorStale = errors.New("the setting changed since this suggestion was made; refresh the advisor and review it again")

// errAdvisorSpread holds memory changes: the history covers the home server only, and a live limit reaches every replica.
var errAdvisorSpread = errors.New("this app runs copies on more than one server and the suggestion only measured one of them; set the memory limit yourself in the app's resource settings")

func advisorMemoryHeld(svc store.DesiredService, t resourceadvisor.ActionType) bool {
	return t == resourceadvisor.ActionSetMemoryLimit && len(svc.ReplicaNodes) > 0
}

// handleResourceAdvisorApply serves POST .../findings/{id}/apply. Without
// confirm it only previews; nothing changes until confirm is true.
func (rt *Router) handleResourceAdvisorApply(w http.ResponseWriter, r *http.Request) {
	var req advisorApplyRequest
	if r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
	}
	if r.URL.Query().Get("confirm") == "true" {
		req.Confirm = true
	}
	f, ok := rt.advisorFindingForWrite(w, r)
	if !ok {
		return
	}
	if f.Action == nil || !f.Action.Appliable() || f.Resource.Kind == resourceadvisor.ResourceNode {
		writeError(w, http.StatusConflict, "this finding has no action the advisor can apply; follow its instructions instead")
		return
	}
	if req.Confirm && req.Value != nil && *req.Value != f.Action.Value {
		writeError(w, http.StatusConflict, "the suggested value changed since the preview; review it again")
		return
	}
	resp := advisorApplyResponse{FindingID: f.ID, Resource: f.Resource, Action: f.Action, ConfirmRequired: !req.Confirm}
	var err error
	switch f.Resource.Kind {
	case resourceadvisor.ResourceApp:
		err = rt.applyAdvisorToApp(r, f, &resp, req.Confirm)
	case resourceadvisor.ResourceDatabase:
		err = rt.applyAdvisorToDatabase(r, f, &resp, req.Confirm)
	}
	if msg, locked := appLockRefusal(err); locked {
		writeError(w, http.StatusLocked, msg)
		return
	}
	switch {
	case errors.Is(err, errAdvisorStale), errors.Is(err, errAdvisorSpread):
		writeError(w, http.StatusConflict, err.Error())
		return
	case errors.Is(err, store.ErrServiceNotFound), errors.Is(err, store.ErrDatabaseNotFound):
		writeError(w, http.StatusNotFound, f.Resource.String()+" not found")
		return
	case err != nil:
		rt.internalError(w, "api: resource advisor apply", err, slog.String("finding", f.ID))
		return
	}
	if resp.Applied {
		rt.advisor.invalidate()
		rt.logger.Info("resource advisor: applied", slog.String("finding", f.ID), slog.String("resource", f.Resource.String()), slog.String("actor", rt.eventActor(r)))
	}
	writeJSON(w, http.StatusOK, resp)
}

// withAction returns the settings after f's action, or errAdvisorStale when
// the current value no longer matches what the finding saw.
func withAction(before advisorSettings, a resourceadvisor.Action) (advisorSettings, error) {
	after := before
	switch a.Type {
	case resourceadvisor.ActionSetMemoryLimit:
		if before.MemoryBytes != a.Current {
			return after, errAdvisorStale
		}
		after.MemoryBytes = a.Value
	case resourceadvisor.ActionSetCPULimit:
		if before.NanoCPUs != a.Current {
			return after, errAdvisorStale
		}
		after.NanoCPUs = a.Value
	case resourceadvisor.ActionEnableSleep:
		if before.SleepIdleMinutes != 0 {
			return after, errAdvisorStale
		}
		after.SleepIdleMinutes = int(a.Value)
	}
	return after, nil
}

func resourcesWith(r *store.ServiceResources, s advisorSettings) *store.ServiceResources {
	out := store.ServiceResources{}
	if r != nil {
		out = *r
	}
	out.SwapMemoryBytes = swapForMemory(out.MemoryBytes, s.MemoryBytes, out.SwapMemoryBytes)
	out.MemoryBytes, out.NanoCPUs = s.MemoryBytes, s.NanoCPUs
	return &out
}

func (rt *Router) applyAdvisorToApp(r *http.Request, f resourceadvisor.Finding, resp *advisorApplyResponse, confirm bool) error {
	ctx := r.Context()
	existing, err := rt.apps.GetDesiredService(ctx, f.Resource.Name)
	if err != nil {
		return err
	}
	if advisorMemoryHeld(*existing, f.Action.Type) {
		return errAdvisorSpread
	}
	if existing.Resources != nil {
		resp.Before.MemoryBytes, resp.Before.NanoCPUs = existing.Resources.MemoryBytes, existing.Resources.NanoCPUs
	}
	if sl, err := rt.appSleep.GetAppSleep(ctx, f.Resource.Name); err == nil {
		resp.Before.SleepIdleMinutes = sl.IdleMinutes
	}
	if resp.After, err = withAction(resp.Before, *f.Action); err != nil || !confirm {
		return err
	}
	if err := rt.appLockError(ctx, f.Resource.Name); err != nil {
		return err
	}
	if f.Action.Type == resourceadvisor.ActionEnableSleep {
		if err := rt.appSleep.SetAppSleepIdle(ctx, f.Resource.Name, resp.After.SleepIdleMinutes, time.Now()); err != nil {
			return err
		}
		e := store.SleepEvent{ServiceName: f.Resource.Name, Kind: store.SleepEventEnabled, At: time.Now(), Reason: store.SleepReasonAPI, IdleMinutes: resp.After.SleepIdleMinutes, Actor: rt.eventActor(r)}
		if resp.Before.SleepIdleMinutes > 0 {
			e.Kind, e.Detail = store.SleepEventChanged, fmt.Sprintf("idle minutes: %d", resp.After.SleepIdleMinutes)
		}
		if resp.Before.SleepIdleMinutes != resp.After.SleepIdleMinutes {
			rt.recordSleepEvent(ctx, e)
		}
		resp.Applied = true
		return nil
	}
	dimension, from, to := advisorChange(f.Action.Type, resp.Before, resp.After)
	desired, applied, err := rt.saveAdvisorLimits(ctx, *existing, dimension, from, to)
	if err != nil {
		return err
	}
	resp.Applied, resp.AppliedLive = true, applied
	for _, ev := range updateEvents(f.Resource.Name, *existing, desired) {
		rt.recordAppEvent(r, ev)
	}
	return nil
}

// advisorChange names the one limit an action changes and its old and new value.
func advisorChange(t resourceadvisor.ActionType, before, after advisorSettings) (string, int64, int64) {
	if t == resourceadvisor.ActionSetCPULimit {
		return advisorDimensionCPU, before.NanoCPUs, after.NanoCPUs
	}
	return advisorDimensionMemory, before.MemoryBytes, after.MemoryBytes
}

func advisorLimit(s *advisorSettings, dimension string) *int64 {
	if dimension == advisorDimensionCPU {
		return &s.NanoCPUs
	}
	return &s.MemoryBytes
}

// saveAdvisorLimits is the one write path for manual and automatic limit changes. It moves
// only the named limit and gives errAdvisorStale when that limit is no longer from.
func (rt *Router) saveAdvisorLimits(ctx context.Context, existing store.DesiredService, dimension string, from, to int64) (store.DesiredService, bool, error) {
	desired, live, err := rt.saveAdvisorLimitsCounted(ctx, existing, dimension, from, to)
	return desired, live.Applied > 0, err
}

// saveAdvisorLimitsCounted is saveAdvisorLimits with the replicas that took the limit live.
func (rt *Router) saveAdvisorLimitsCounted(ctx context.Context, existing store.DesiredService, dimension string, from, to int64) (store.DesiredService, liveApplyCount, error) {
	stale := false
	change := func(base store.DesiredService) store.DesiredService {
		limits := advisorLimitsOf(base)
		value := advisorLimit(&limits, dimension)
		if stale = *value != from; stale {
			return base
		}
		*value = to
		base.Resources = resourcesWith(base.Resources, limits)
		return base
	}
	first := change(existing)
	desired, err := store.SaveRebased(ctx, first, rt.apps.GetDesiredService, saveUnlessStale(&stale, rt.apps.SaveDesiredService), change)
	if err != nil {
		return desired, liveApplyCount{}, err
	}
	live := liveApplyCount{Replicas: len(desiredServiceContainerNames(desired))}
	if saved, err := rt.apps.GetDesiredService(ctx, existing.Name); err == nil {
		live = rt.applyResourcesLiveCounted(ctx, *saved)
	}
	return desired, live, nil
}

// saveUnlessStale refuses the write once a rebase has found the limit already changed.
func saveUnlessStale(stale *bool, save func(context.Context, store.DesiredService) error) func(context.Context, store.DesiredService) error {
	return func(ctx context.Context, svc store.DesiredService) error {
		if *stale {
			return errAdvisorStale
		}
		return save(ctx, svc)
	}
}

func (rt *Router) applyAdvisorToDatabase(r *http.Request, f resourceadvisor.Finding, resp *advisorApplyResponse, confirm bool) error {
	ctx := r.Context()
	// Held from the read to the save, so a delete in between cannot be undone by the upsert.
	defer lockAppName(f.Resource.Name)()
	existing, err := rt.databases.GetDesiredDatabase(ctx, f.Resource.Name)
	if err != nil {
		return err
	}
	if existing.Resources != nil {
		resp.Before.MemoryBytes, resp.Before.NanoCPUs = existing.Resources.MemoryBytes, existing.Resources.NanoCPUs
	}
	if f.Action.Type == resourceadvisor.ActionEnableSleep {
		return errAdvisorStale
	}
	if resp.After, err = withAction(resp.Before, *f.Action); err != nil || !confirm {
		return err
	}
	desired := *existing
	desired.Resources = resourcesWith(existing.Resources, resp.After)
	if err := rt.databases.SaveDesiredDatabase(ctx, desired); err != nil {
		return err
	}
	resp.Applied = true
	if saved, err := rt.databases.GetDesiredDatabase(ctx, f.Resource.Name); err == nil {
		resp.AppliedLive = rt.applyResourcesLive(ctx, saved.NodeID, databaseContainerName(f.Resource.Name), saved.Resources)
	}
	return nil
}
