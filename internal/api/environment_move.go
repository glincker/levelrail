package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/store"
)

type environmentMoveKind string

const (
	environmentMoveApp      environmentMoveKind = "app"
	environmentMoveDatabase environmentMoveKind = "database"
)

var errNoDatabaseEnvironmentStore = errors.New("api: database store cannot set environments")

type databaseEnvironmentStore interface {
	SetDatabaseEnvironment(ctx context.Context, databaseName, envID string) error
	DatabaseNamesInEnvironment(ctx context.Context, envID string) (map[string]bool, error)
}

// environmentMove is one request to retag an app or database.
type environmentMove struct {
	kind      environmentMoveKind
	name      string
	currentID string
	targetID  string
	confirm   bool
	freeze    freezeOverride
}

// moveToEnvironment retags an app or database. A protected source or
// target needs confirm: true and then becomes a pending approval; the
// freeze gate always applies. It writes its own response.
func (rt *Router) moveToEnvironment(w http.ResponseWriter, r *http.Request, m environmentMove) {
	ctx := r.Context()
	if m.targetID == m.currentID {
		rt.writeMovedResource(w, r, m)
		return
	}
	var target, source store.Environment
	if !rt.authorizeRefs(w, r, AbilityWrite, notFoundAs(http.StatusBadRequest, "unknown environment_id"), environmentRef(m.targetID)) {
		return
	}
	if m.targetID != "" {
		e, err := rt.environments.GetEnvironment(ctx, m.targetID)
		if errors.Is(err, store.ErrEnvironmentNotFound) {
			writeError(w, http.StatusBadRequest, "unknown environment_id")
			return
		}
		if err != nil {
			rt.internalError(w, "api: move to environment: load target failed", err, slog.String("name", m.name))
			return
		}
		target = e
	}
	if m.currentID != "" {
		e, err := rt.environments.GetEnvironment(ctx, m.currentID)
		switch {
		case err == nil:
			source = e
		case errors.Is(err, store.ErrEnvironmentNotFound):
		default:
			rt.internalError(w, "api: move to environment: load source failed", err, slog.String("name", m.name))
			return
		}
	}
	if m.kind == environmentMoveApp {
		mounts, err := rt.bindMountsOf(ctx, m.name)
		if err != nil {
			rt.internalError(w, "api: move to environment: check host mounts failed", err, slog.String("name", m.name))
			return
		}
		if rt.refuseBindMountJoin(w, r, mounts, "", m.targetID) {
			return
		}
	}
	note, ok := rt.freezeGate(w, r, m.name, m.freeze)
	if !ok {
		return
	}
	gate := protectedMoveEnvironment(source, target)
	if gate.ID == "" && m.kind == environmentMoveApp {
		// A move in or out would otherwise carry an unapproved release past the deploy hold.
		if rt.riskyDeployGate(ctx, target) {
			gate = target
		} else if rt.riskyDeployGate(ctx, source) {
			gate = source
		}
	}
	if gate.ID != "" {
		if gate.Protected && !m.confirm {
			writeEnvironmentConfirmationRequired(w, gate)
			return
		}
		rt.requestMoveApproval(w, r, m, gate, note)
		return
	}
	if m.kind == environmentMoveApp {
		// The keys may have changed since the check above, which also covers a parked move.
		release, ok := rt.holdBindMountJoinOrWrite(w, r, m.name, "", m.targetID)
		if !ok {
			return
		}
		defer release()
	}
	if err := rt.applyEnvironmentMove(ctx, m.kind, m.name, m.targetID); err != nil {
		rt.writeMoveError(w, m, err)
		return
	}
	rt.recordMoveEvent(r, m, source, target)
	rt.writeMovedResource(w, r, m)
}

// protectedMoveEnvironment returns the protected environment a move touches,
// preferring the target, or a zero value when neither is protected.
func protectedMoveEnvironment(source, target store.Environment) store.Environment {
	if target.Protected {
		return target
	}
	if source.Protected {
		return source
	}
	return store.Environment{}
}

func (rt *Router) requestMoveApproval(w http.ResponseWriter, r *http.Request, m environmentMove, gate store.Environment, note string) {
	action := store.DeployApprovalActionMoveApp
	if m.kind == environmentMoveDatabase {
		action = store.DeployApprovalActionMoveDatabase
	}
	// Two identical requests at once must not both find nothing pending and file twice.
	defer lockAppName("approval/" + m.name)()
	approval, found, err := rt.pendingOwnApproval(r, store.DeployApproval{
		Action: action, ServiceName: m.name, EnvironmentID: gate.ID, Image: m.targetID, FreezeOverride: note,
	})
	if err != nil {
		rt.internalError(w, "api: move to environment: find pending approval failed", err, slog.String("name", m.name))
		return
	}
	if !found {
		var ok bool
		approval, ok = rt.requestDeployApproval(w, r, gate, m.name, "", action, m.targetID, deployApprovalOptions{freezeOverride: note})
		if !ok {
			return
		}
	}
	writeJSON(w, http.StatusAccepted, deployTriggerResult{PendingApproval: &approval})
}

func (rt *Router) applyEnvironmentMove(ctx context.Context, kind environmentMoveKind, name, targetID string) error {
	if kind == environmentMoveDatabase {
		ds, ok := rt.databases.(databaseEnvironmentStore)
		if !ok {
			return errNoDatabaseEnvironmentStore
		}
		release, err := rt.holdBranches(ctx, name)
		if err != nil {
			return err
		}
		defer release()
		return ds.SetDatabaseEnvironment(ctx, name, targetID)
	}
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		return err
	}
	// The environment of an app decides whether the branches it uses may be refreshed.
	release, err := rt.holdBranches(ctx, svc.DatabaseRefs()...)
	if err != nil {
		return err
	}
	defer release()
	if err := rt.environments.SetServiceEnvironment(ctx, name, targetID); err != nil {
		return err
	}
	// The active environment picks the routed domain set.
	rt.nudgeReconciler()
	return nil
}

func (rt *Router) writeMoveError(w http.ResponseWriter, m environmentMove, err error) {
	switch {
	case errors.Is(err, errBranchBusy):
		writeError(w, http.StatusConflict, msgDatabaseBusy)
	case errors.Is(err, store.ErrServiceNotFound):
		writeError(w, http.StatusNotFound, "app not found")
	case errors.Is(err, store.ErrDatabaseNotFound):
		writeError(w, http.StatusNotFound, "database not found")
	default:
		rt.internalError(w, "api: move to environment failed", err, slog.String("name", m.name))
	}
}

func (rt *Router) writeMovedResource(w http.ResponseWriter, r *http.Request, m environmentMove) {
	if m.kind == environmentMoveDatabase {
		rt.reloadAndWriteDatabase(w, r, m.name, "set database environment")
		return
	}
	rt.reloadAndWriteApp(w, r, m.name, "set app environment")
}

func (rt *Router) recordMoveEvent(r *http.Request, m environmentMove, source, target store.Environment) {
	rt.logger.Info("api: environment changed", slog.String("kind", string(m.kind)), slog.String("name", m.name), slog.String("from", source.ID), slog.String("to", target.ID))
	if m.kind != environmentMoveApp {
		return
	}
	rt.recordAppEvent(r, store.AppEvent{AppName: m.name, Kind: store.AppEventConfigChange, Title: "Environment changed", Detail: environmentLabel(source) + " to " + environmentLabel(target)})
}

func environmentLabel(e store.Environment) string {
	if e.ID == "" {
		return "none"
	}
	return e.Name
}

// applyMoveApproval runs a claimed environment move; the caller records the
// decision. The approval's Image column carries the target environment id.
func (rt *Router) applyMoveApproval(ctx context.Context, a store.DeployApproval) (deployApprovalDecisionResponse, error) {
	kind := environmentMoveApp
	if a.Action == store.DeployApprovalActionMoveDatabase {
		kind = environmentMoveDatabase
	}
	if a.Image != "" {
		if _, err := rt.environments.GetEnvironment(ctx, a.Image); err != nil {
			return deployApprovalDecisionResponse{}, &deployApprovalDecisionError{http.StatusConflict, "the target environment no longer exists"}
		}
	}
	if _, err := rt.approvalFreezeNote(ctx, a); err != nil {
		return deployApprovalDecisionResponse{}, err
	}
	if kind == environmentMoveApp {
		// The tier may have gained such keys since the request, so the requester is checked again.
		defer lockRunKeys()()
		if err := rt.checkMoveApprovalMounts(ctx, a); err != nil {
			return deployApprovalDecisionResponse{}, err
		}
	}
	if err := rt.applyEnvironmentMove(ctx, kind, a.ServiceName, a.Image); err != nil {
		if errors.Is(err, errBranchBusy) {
			return deployApprovalDecisionResponse{}, &deployApprovalDecisionError{http.StatusConflict, msgDatabaseBusy}
		}
		if errors.Is(err, store.ErrServiceNotFound) || errors.Is(err, store.ErrDatabaseNotFound) {
			return deployApprovalDecisionResponse{}, &deployApprovalDecisionError{http.StatusConflict, a.ServiceName + " no longer exists"}
		}
		return deployApprovalDecisionResponse{}, err
	}
	var resp deployApprovalDecisionResponse
	if kind == environmentMoveApp {
		if svc, err := rt.apps.GetDesiredService(ctx, a.ServiceName); err == nil {
			resp.App = toAppResource(*svc)
		}
	}
	return resp, nil
}

func (rt *Router) checkMoveApprovalMounts(ctx context.Context, a store.DeployApproval) error {
	holds, err := rt.tiersHoldRunKeys(ctx, envTier{sharedKindEnvironment, a.Image})
	if err != nil || !holds {
		return err
	}
	mounts, err := rt.bindMountsOf(ctx, a.ServiceName)
	if err != nil {
		return err
	}
	msg, err := rt.bindMountRequesterRefusal(ctx, mounts, a.ServiceName, a.RequestedByType, a.RequestedBy)
	if err != nil {
		return err
	}
	if msg != "" {
		return &deployApprovalDecisionError{http.StatusConflict, msg}
	}
	return nil
}

type setDatabaseEnvironmentRequest struct {
	EnvironmentID string `json:"environment_id"`
	Confirm       bool   `json:"confirm,omitempty"`
	freezeOverride
}

// handleSetDatabaseEnvironment handles PUT /api/v1/databases/{name}/environment.
func (rt *Router) handleSetDatabaseEnvironment(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var req setDatabaseEnvironmentRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if _, err := rt.databases.GetDesiredDatabase(r.Context(), name); errors.Is(err, store.ErrDatabaseNotFound) {
		writeError(w, http.StatusNotFound, "database not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: set database environment: load failed", err, slog.String("name", name))
		return
	}
	ref, err := rt.environments.EnvironmentOfDatabase(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: set database environment: resolve current failed", err, slog.String("name", name))
		return
	}
	current := ""
	if ref != nil {
		current = ref.ID
	}
	rt.moveToEnvironment(w, r, environmentMove{
		kind: environmentMoveDatabase, name: name, currentID: current,
		targetID: req.EnvironmentID, confirm: req.Confirm, freeze: req.freezeOverride,
	})
}

// filterDatabasesByEnvironment applies ?environment=<id or name> to a database list.
func (rt *Router) filterDatabasesByEnvironment(r *http.Request, dbs []store.DesiredDatabase) ([]store.DesiredDatabase, error) {
	want := r.URL.Query().Get("environment")
	ds, ok := rt.databases.(databaseEnvironmentStore)
	if want == "" || !ok {
		return dbs, nil
	}
	envID := want
	if e, err := rt.environments.GetEnvironment(r.Context(), want); err == nil {
		envID = e.ID
	} else if all, listErr := rt.environments.ListAllEnvironments(r.Context()); listErr == nil {
		for _, e := range all {
			if e.Name == want {
				envID = e.ID
				break
			}
		}
	}
	members, err := ds.DatabaseNamesInEnvironment(r.Context(), envID)
	if err != nil {
		return nil, err
	}
	out := dbs[:0:0]
	for _, d := range dbs {
		if members[d.Name] {
			out = append(out, d)
		}
	}
	return out, nil
}
