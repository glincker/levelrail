package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/hostpatch"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	maxPatchSafetyBody        = 1 << 10
	defaultPatchSafetyTimeout = 30 * time.Minute
)

var errNoBackupRunner = errors.New("backups are not configured on this control plane")

type patchSafetyStore interface {
	PatchSafetyEnabled(ctx context.Context, nodeID string) (bool, error)
	SetPatchSafety(ctx context.Context, nodeID string, on bool) error
}

type patchSafetyDatabase struct {
	Name    string `json:"name"`
	Skipped string `json:"skipped,omitempty"`
	Missing bool   `json:"missing_target,omitempty"`
}

type patchSafetyResource struct {
	Enabled   bool                  `json:"enabled"`
	Databases []patchSafetyDatabase `json:"databases"`
}

func (rt *Router) registerPatchSafetyRoutes(mux *http.ServeMux) {
	// ref: 899f99d01404
	// Whether a server backs its databases up before a patch run, and which ones.
	mux.HandleFunc("GET /api/v1/nodes/{id}/patch-safety", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleGetNodePatchSafety))
	// Turn the backup before patching on or off.
	mux.HandleFunc("PUT /api/v1/nodes/{id}/patch-safety", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleSetNodePatchSafety))
}

func (rt *Router) patchSafetyTargets(ctx context.Context, nodeID string) ([]hostpatch.SafetyTarget, error) {
	if rt.databases == nil {
		return nil, nil
	}
	keys := []string{nodeID}
	if rt.isLocalGuardNode(nodeID) {
		keys = []string{"", rt.localNodeID}
	}
	var out []hostpatch.SafetyTarget
	seen := map[string]bool{}
	for _, k := range keys {
		dbs, err := rt.databases.ListDesiredDatabasesByNode(ctx, k)
		if err != nil {
			return nil, fmt.Errorf("list databases on node: %w", err)
		}
		for _, d := range dbs {
			if seen[d.Name] {
				continue
			}
			seen[d.Name] = true
			t := hostpatch.SafetyTarget{Name: d.Name, Engine: d.Engine, HasTarget: d.BackupTargetID != ""}
			switch {
			case !store.EngineSupportsBackups(d.Engine):
				t.Skip = "this engine has no backups"
			case d.Suspended:
				t.Skip = "the database is stopped"
			}
			out = append(out, t)
		}
	}
	return out, nil
}

// patchSafetyBackup runs before an apply. It reports false after answering the
// request, so no patch starts without the backups.
func (rt *Router) patchSafetyBackup(w http.ResponseWriter, r *http.Request, p *nodePatcher, nodeID, previewID string) bool {
	st, ok := rt.nodes.(patchSafetyStore)
	if !ok {
		return true
	}
	on, err := st.PatchSafetyEnabled(r.Context(), nodeID)
	if err != nil {
		rt.internalError(w, "api: node patch: read safety setting failed", err, slog.String("node_id", nodeID))
		return false
	}
	if !on {
		return true
	}
	p.mu.Lock()
	rec, have := p.previews[nodeID]
	busy := p.busy[nodeID]
	p.mu.Unlock()
	if busy || !have || rec.id != previewID || time.Now().After(rec.expires) {
		return true // the apply itself refuses these, without a backup first
	}
	if err := rt.backupBeforeHostChange(r.Context(), nodeID); err != nil {
		writeCodedError(w, http.StatusConflict, "safety_backup_failed", "the patch did not start: "+err.Error())
		return false
	}
	return true
}

const patchPhaseBackup = "backup"

// patchSafetyWanted reads the server's setting; false ok means the request was answered.
func (rt *Router) patchSafetyWanted(w http.ResponseWriter, r *http.Request, nodeID string) (on, ok bool) {
	st, has := rt.nodes.(patchSafetyStore)
	if !has {
		return false, true
	}
	on, err := st.PatchSafetyEnabled(r.Context(), nodeID)
	if err != nil {
		rt.internalError(w, "api: node patch: read safety setting failed", err, slog.String("node_id", nodeID))
		return false, false
	}
	return on, true
}

// rebootSafetyBackup applies the patch safety setting to a manual restart; false means answered.
func (rt *Router) rebootSafetyBackup(w http.ResponseWriter, r *http.Request) bool {
	key := rt.guardKey(rt.localNodeID)
	on, ok := rt.patchSafetyWanted(w, r, key)
	if !ok || !on {
		return ok
	}
	if err := rt.backupBeforeHostChange(r.Context(), key); err != nil {
		writeCodedError(w, http.StatusConflict, "safety_backup_failed", "the server was not restarted: "+err.Error())
		return false
	}
	return true
}

// backupBeforePatchRun fails the run when a backup fails or a deploy began meanwhile.
func (rt *Router) backupBeforePatchRun(ctx context.Context, p *nodePatcher, run *nodePatchRun) bool {
	err := rt.backupBeforeHostChange(ctx, run.NodeID)
	if err == nil && rt.patchDeployBusy(ctx) {
		err = errors.New("a deploy started during the backups")
	}
	run.Phase = ""
	if err != nil {
		now := time.Now()
		run.Status, run.FinishedAt = patchRunFailed, &now
		run.Error = "the patch did not start: " + err.Error()
	}
	p.update(*run)
	return err == nil
}

// backupBeforeHostChange backs up every database of a server, within the time limit.
func (rt *Router) backupBeforeHostChange(ctx context.Context, nodeID string) error {
	targets, err := rt.patchSafetyTargets(ctx, nodeID)
	if err != nil {
		return err
	}
	timeout := rt.runtimeSettings.Duration(ctx, runtimesettings.KeyNodesPatchSafetyTimeout)
	if timeout <= 0 {
		timeout = defaultPatchSafetyTimeout
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()
	return hostpatch.SafetyBackup(ctx, targets, func(ctx context.Context, name string) error {
		if rt.backupRunner == nil {
			return errNoBackupRunner
		}
		id, err := randomBackupHistoryID()
		if err != nil {
			return err
		}
		return rt.runOverdueDatabaseBackup(ctx, id, name)
	})
}

func (rt *Router) patchSafetyStatus(w http.ResponseWriter, r *http.Request, st patchSafetyStore, id string) {
	on, err := st.PatchSafetyEnabled(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: patch safety: read failed", err, slog.String("node_id", id))
		return
	}
	targets, err := rt.patchSafetyTargets(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: patch safety: list databases failed", err, slog.String("node_id", id))
		return
	}
	out := patchSafetyResource{Enabled: on, Databases: []patchSafetyDatabase{}}
	for _, t := range targets {
		out.Databases = append(out.Databases, patchSafetyDatabase{Name: t.Name, Skipped: t.Skip, Missing: t.Skip == "" && !t.HasTarget})
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) handleGetNodePatchSafety(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.nodes.(patchSafetyStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "patch safety is not configured on this control plane")
		return
	}
	rt.patchSafetyStatus(w, r, st, rt.guardKey(r.PathValue("id")))
}

func (rt *Router) handleSetNodePatchSafety(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.nodes.(patchSafetyStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "patch safety is not configured on this control plane")
		return
	}
	body, ok := decodeJSON[struct {
		Enabled bool `json:"enabled"`
	}](w, r, maxPatchSafetyBody)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if _, err := rt.nodes.GetNode(r.Context(), id); errors.Is(err, store.ErrNodeNotFound) && !rt.isLocalGuardNode(id) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	} else if err != nil && !errors.Is(err, store.ErrNodeNotFound) {
		rt.internalError(w, "api: patch safety: load node failed", err, slog.String("node_id", id))
		return
	}
	// The apply looks the setting up under the same key.
	id = rt.guardKey(id)
	if err := st.SetPatchSafety(r.Context(), id, body.Enabled); err != nil {
		rt.internalError(w, "api: patch safety: save failed", err, slog.String("node_id", id))
		return
	}
	rt.patchSafetyStatus(w, r, st, id)
}
