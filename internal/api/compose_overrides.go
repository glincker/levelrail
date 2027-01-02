package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/autoscale"
	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/store"
)

type composeOverrideStore interface {
	ListComposeServiceOverrides(ctx context.Context, appID string) (map[string]store.ComposeServiceOverride, error)
	SetComposeServiceOverride(ctx context.Context, appID string, o store.ComposeServiceOverride) error
}

// composeServiceSize is one size set; zero means unlimited for memory and CPU.
type composeServiceSize struct {
	MemoryBytes int64 `json:"memory_bytes"`
	NanoCPUs    int64 `json:"nano_cpus"`
	Replicas    int   `json:"replicas"`
}

type composeOverrideResource struct {
	Service string             `json:"service"`
	File    composeServiceSize `json:"file"`
	// Override holds only the overridden fields, zero elsewhere.
	Override composeServiceSize `json:"override"`
	Differs  bool               `json:"differs"`
}

func (rt *Router) registerComposeOverrideRoutes(mux *http.ServeMux) {
	// ref: b34b7151f84b
	// Per service overrides of a stack.
	mux.HandleFunc("GET /api/v1/apps/{name}/compose/overrides", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListComposeOverrides))
	// Replaces the override of one stack service.
	mux.HandleFunc("PUT /api/v1/apps/{name}/compose/services/{service}/override", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleSetComposeOverride))
}

// mergeComposeOverride lays o over svc's file values.
func mergeComposeOverride(svc *store.DesiredService, o store.ComposeServiceOverride) {
	if o.Replicas > 0 {
		svc.Replicas = o.Replicas
	}
	if o.MemoryBytes == 0 && o.NanoCPUs == 0 {
		return
	}
	res := store.ServiceResources{}
	if svc.Resources != nil {
		res = *svc.Resources
	}
	if o.MemoryBytes > 0 {
		res.SwapMemoryBytes = swapForMemory(res.MemoryBytes, o.MemoryBytes, res.SwapMemoryBytes)
		res.MemoryBytes = o.MemoryBytes
		res.RequestMemoryBytes = min(res.RequestMemoryBytes, o.MemoryBytes)
	}
	if o.NanoCPUs > 0 {
		res.NanoCPUs = o.NanoCPUs
		res.RequestNanoCPUs = min(res.RequestNanoCPUs, o.NanoCPUs)
	}
	svc.Resources = &res
}

// applyComposeOverrides keeps stored sizes through every deploy of the stack's file.
func (rt *Router) applyComposeOverrides(ctx context.Context, appID string, services []store.DesiredService) error {
	st, ok := rt.apps.(composeOverrideStore)
	if !ok {
		return nil
	}
	overrides, err := st.ListComposeServiceOverrides(ctx, appID)
	if err != nil {
		return err
	}
	for i := range services {
		if o, ok := overrides[strings.TrimPrefix(services[i].Name, appID+"-")]; ok {
			mergeComposeOverride(&services[i], o)
		}
	}
	return nil
}

func composeSizeOf(svc store.DesiredService) composeServiceSize {
	out := composeServiceSize{Replicas: max(svc.Replicas, 1)}
	if svc.Resources != nil {
		out.MemoryBytes, out.NanoCPUs = svc.Resources.MemoryBytes, svc.Resources.NanoCPUs
	}
	return out
}

// composeFileServices translates the latest file as written, with no override applied.
func composeFileServices(appID string, rev store.ComposeRevision) (map[string]store.DesiredService, error) {
	f, err := compose.Parse([]byte(rev.Compose))
	if err != nil {
		return nil, err
	}
	if _, err := f.ApplyProfiles(rev.Profiles); err != nil {
		return nil, err
	}
	// Capabilities do not change sizes, and the stored file may predate today's grants.
	f.DropUngrantedCaps, f.TolerateUndeclaredNetworks = true, true
	services, _, err := compose.ToDesiredServices(appID, f)
	if err != nil {
		return nil, err
	}
	out := make(map[string]store.DesiredService, len(services))
	for _, s := range services {
		out[strings.TrimPrefix(s.Name, appID+"-")] = s
	}
	return out, nil
}

func composeOverrideView(key string, file store.DesiredService, o store.ComposeServiceOverride) composeOverrideResource {
	out := composeOverrideResource{
		Service: key, File: composeSizeOf(file),
		Override: composeServiceSize{MemoryBytes: o.MemoryBytes, NanoCPUs: o.NanoCPUs, Replicas: o.Replicas},
	}
	effective := file
	mergeComposeOverride(&effective, o)
	out.Differs = composeSizeOf(effective) != out.File
	return out
}

func (rt *Router) loadComposeOverrides(w http.ResponseWriter, r *http.Request, appID string) (composeOverrideStore, map[string]store.DesiredService, []store.DesiredService, map[string]store.ComposeServiceOverride, bool) {
	st, ok := rt.apps.(composeOverrideStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "service overrides are not available on this store")
		return nil, nil, nil, nil, false
	}
	rev, members, ok := rt.latestComposeRevision(w, r, appID)
	if !ok {
		return nil, nil, nil, nil, false
	}
	file, err := composeFileServices(appID, rev)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return nil, nil, nil, nil, false
	}
	overrides, err := st.ListComposeServiceOverrides(r.Context(), appID)
	if err != nil {
		rt.internalError(w, "api: compose overrides: load failed", err, slog.String("app", appID))
		return nil, nil, nil, nil, false
	}
	return st, file, members, overrides, true
}

// handleListComposeOverrides handles GET /api/v1/apps/{name}/compose/overrides.
func (rt *Router) handleListComposeOverrides(w http.ResponseWriter, r *http.Request) {
	appID := r.PathValue("name")
	_, file, _, overrides, ok := rt.loadComposeOverrides(w, r, appID)
	if !ok {
		return
	}
	out := make([]composeOverrideResource, 0, len(file))
	for key, svc := range file {
		out = append(out, composeOverrideView(key, svc, overrides[key]))
	}
	slices.SortFunc(out, func(a, b composeOverrideResource) int { return strings.Compare(a.Service, b.Service) })
	writeJSON(w, http.StatusOK, map[string]any{"app_id": appID, "services": out})
}

// handleSetComposeOverride handles PUT /api/v1/apps/{name}/compose/services/{service}/override.
// The body replaces the override; a zero field goes back to the file's value.
func (rt *Router) handleSetComposeOverride(w http.ResponseWriter, r *http.Request) {
	var req composeServiceSize
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	if req.MemoryBytes < 0 || req.NanoCPUs < 0 || req.Replicas < 0 {
		writeError(w, http.StatusBadRequest, "memory_bytes, nano_cpus and replicas must not be negative")
		return
	}
	if err := rt.checkReplicaCap(r.Context(), req.Replicas); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	appID, key := r.PathValue("name"), r.PathValue("service")
	mu := composeGitLock(appID)
	mu.Lock()
	defer mu.Unlock()
	st, file, members, overrides, ok := rt.loadComposeOverrides(w, r, appID)
	if !ok {
		return
	}
	i := slices.IndexFunc(members, func(s store.DesiredService) bool { return s.Name == appID+"-"+key })
	fileSvc, inFile := file[key]
	if i < 0 || !inFile {
		writeError(w, http.StatusNotFound, "compose service not found")
		return
	}
	existing := members[i]
	override := store.ComposeServiceOverride{Service: key, MemoryBytes: req.MemoryBytes, NanoCPUs: req.NanoCPUs, Replicas: req.Replicas}
	next := composeResized(existing, fileSvc, overrides[key], override)
	if composeSizeOf(next) != composeSizeOf(existing) {
		if !rt.admitComposeResize(w, r, appID, existing, next, req.Replicas) {
			return
		}
		release, ok := rt.admitAppResizeQuota(w, r, existing, next)
		if !ok {
			return
		}
		defer release()
		rebase := func(fresh store.DesiredService) store.DesiredService {
			fresh.Resources, fresh.Replicas = next.Resources, next.Replicas
			return fresh
		}
		if _, err := rt.saveOwned(r.Context(), next, rebase); err != nil {
			rt.internalError(w, "api: compose overrides: resize failed", err, slog.String("service", existing.Name))
			return
		}
		rt.nudgeReconciler()
		rt.changes.Publish(changeCompose, appID)
	}
	if err := st.SetComposeServiceOverride(r.Context(), appID, override); err != nil {
		rt.internalError(w, "api: compose overrides: save failed", err, slog.String("app", appID))
		return
	}
	writeJSON(w, http.StatusOK, composeOverrideView(key, fileSvc, override))
}

// composeResized is existing with the new override, and the file's value for any field that stops being overridden.
func composeResized(existing, file store.DesiredService, prev, next store.ComposeServiceOverride) store.DesiredService {
	out := existing
	res := store.ServiceResources{}
	if existing.Resources != nil {
		res = *existing.Resources
	}
	want := composeSizeOf(file)
	if prev.MemoryBytes > 0 && next.MemoryBytes == 0 {
		res.SwapMemoryBytes = swapForMemory(res.MemoryBytes, want.MemoryBytes, res.SwapMemoryBytes)
		res.MemoryBytes = want.MemoryBytes
	}
	if prev.NanoCPUs > 0 && next.NanoCPUs == 0 {
		res.NanoCPUs = want.NanoCPUs
	}
	if prev.Replicas > 0 && next.Replicas == 0 {
		out.Replicas = file.Replicas
	}
	if existing.Resources != nil || res != (store.ServiceResources{}) {
		out.Resources = &res
	}
	mergeComposeOverride(&out, next)
	return out
}

// admitComposeResize holds a resize to the same gates as recreating the service by hand.
func (rt *Router) admitComposeResize(w http.ResponseWriter, r *http.Request, appID string, existing, next store.DesiredService, replicas int) bool {
	if _, ok := rt.freezeGate(w, r, existing.Name, freezeOverride{}); !ok {
		return false
	}
	if rt.refuseIfProtectedEnvironment(w, r, existing.Name, hintComposeRedeployProtected) {
		return false
	}
	if rt.refuseLockedRecreate(w, r, appID, []store.DesiredService{existing}) {
		return false
	}
	if err := validateServiceResourcesChange(next.Resources, existing.Resources); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return false
	}
	if replicas == 0 {
		return true
	}
	if c := rt.autoscaleController(); c != nil {
		if _, err := c.Store.GetAutoscalePolicy(r.Context(), existing.Name); err == nil {
			writeError(w, http.StatusConflict, fmt.Sprintf("%s is autoscaled: change its min and max instead", existing.Name))
			return false
		} else if !errors.Is(err, autoscale.ErrNotFound) {
			rt.internalError(w, "api: compose resize: read autoscale policy", err, slog.String("name", existing.Name))
			return false
		}
	}
	return true
}
