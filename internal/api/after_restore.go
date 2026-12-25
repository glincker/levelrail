package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/glincker/levelrail/internal/orphans"
	"github.com/glincker/levelrail/internal/store"
)

const (
	auditAfterRestoreKept   = "after_restore.container_kept"
	maxAfterRestoreKeep     = 500
	msgAfterRestoreAdmin    = "only an instance admin can review containers after a restore"
	msgAfterRestoreNotReady = "orphan detection is not configured on this control plane"
)

type afterRestoreKeepRequest struct {
	Items []orphans.ReviewRef `json:"items"`
}

type afterRestoreRemoveRequest struct {
	ServerID    string `json:"server_id"`
	ContainerID string `json:"container_id"`
	// Confirm repeats the container name.
	Confirm string `json:"confirm"`
}

type afterRestoreDoneRequest struct {
	// ReviewID is the id of the list the caller was shown.
	ReviewID string `json:"review_id"`
}

// afterRestoreCaller answers the request unless a human instance admin sent it.
func (rt *Router) afterRestoreCaller(w http.ResponseWriter, r *http.Request) bool {
	// ref: a589c59b1f7d
	if !rt.hostAdminCaller(w, r, msgAfterRestoreAdmin) {
		return false
	}
	if rt.orphanReaper == nil {
		writeError(w, http.StatusNotImplemented, msgAfterRestoreNotReady)
		return false
	}
	return true
}

// takeBackRequest lets an instance admin create an app under a name that is held after a restore, with the
// volumes it had. Anybody else gets the request back unchanged, and the store refuses the name.
func (rt *Router) takeBackRequest(r *http.Request, name string) (*http.Request, bool) {
	container, volume := rt.orphanReaper.HeldName(r.Context(), store.NameKindApp, name)
	if !container && !volume {
		return r, false
	}
	if _, restricted := rt.restrictedAgent(r); restricted || rt.callerIsAgent(r) || !callerIsInstance(r) {
		return r, false
	}
	if _, _, abilities, err := rt.callerPrincipal(r); err != nil || !hasAbility(abilities, AbilityRoot) {
		return r, false
	}
	return r.WithContext(store.WithNameTakeBack(r.Context(), name)), true
}

// undoNameContext lets an undo bring back a deleted app or database onto its own held volumes. An unknown
// container means the name was used again since, so that one stays held.
func (rt *Router) undoNameContext(ctx context.Context, own store.NameKind, name string) context.Context {
	if container, _ := rt.orphanReaper.HeldName(ctx, own, name); container {
		return ctx
	}
	return store.WithNameTakeBack(ctx, name)
}

func (rt *Router) writeAfterRestoreError(w http.ResponseWriter, msg string, err error) {
	switch {
	case errors.Is(err, orphans.ErrNotInReview):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, orphans.ErrNoHold), errors.Is(err, orphans.ErrOnlyCopy), errors.Is(err, orphans.ErrReviewChanged),
		errors.Is(err, orphans.ErrReviewUndecided), errors.Is(err, orphans.ErrReviewUnreachable), errors.Is(err, orphans.ErrReviewVolumes):
		writeError(w, http.StatusConflict, err.Error())
	default:
		rt.internalError(w, msg, err)
	}
}

// handleGetAfterRestore lists the containers that run here but are missing from the restored
// database, with their image, ports, volumes and variable names. Variable values are never returned.
func (rt *Router) handleGetAfterRestore(w http.ResponseWriter, r *http.Request) {
	if !rt.afterRestoreCaller(w, r) {
		return
	}
	rev, err := rt.orphanReaper.Review(r.Context())
	if err != nil {
		rt.internalError(w, "api: after restore review failed", err)
		return
	}
	writeJSON(w, http.StatusOK, rev)
}

// handleKeepAfterRestore records that the named containers stay, so clean up never removes them.
// It starts, stops and changes no container.
func (rt *Router) handleKeepAfterRestore(w http.ResponseWriter, r *http.Request) {
	if !rt.afterRestoreCaller(w, r) {
		return
	}
	var req afterRestoreKeepRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if len(req.Items) == 0 || len(req.Items) > maxAfterRestoreKeep {
		writeError(w, http.StatusBadRequest, "name between 1 and 500 containers to keep")
		return
	}
	items, err := rt.orphanReaper.Keep(r.Context(), req.Items, rt.actorLabel(r))
	if err != nil {
		rt.writeAfterRestoreError(w, "api: keep container after restore failed", err)
		return
	}
	// One audit row per container, since one request can decide many.
	actor := rt.accessActor(r)
	for _, it := range items {
		detail, _ := json.Marshal(afterRestoreAudit(it))
		rt.recordAuditDetail(r.Context(), r, AbilityRoot, actor.kind, actor.id, actor.name, http.StatusOK, "", auditAfterRestoreKept, string(detail))
	}
	writeJSON(w, http.StatusOK, map[string]int{"kept": len(items)})
}

func afterRestoreAudit(it orphans.ReviewItem) map[string]string {
	return map[string]string{"container": it.Name, "container_id": it.ContainerID, "server_id": it.ServerID, "image": it.Image, "reason": string(it.Reason)}
}

// handleRemoveAfterRestore deletes one container the restored database does not know, for good. Its
// named volumes stay. The name must be repeated, and the container must still be the one that was listed.
func (rt *Router) handleRemoveAfterRestore(w http.ResponseWriter, r *http.Request) {
	if !rt.afterRestoreCaller(w, r) {
		return
	}
	var req afterRestoreRemoveRequest
	if !decodeReq(w, r, &req) {
		return
	}
	name := r.PathValue("name")
	if req.Confirm != name {
		writeError(w, http.StatusBadRequest, "repeat the container name to remove it")
		return
	}
	// A closed browser tab must not leave the removal half done.
	it, err := rt.orphanReaper.RemoveReviewed(context.WithoutCancel(r.Context()), orphans.ReviewRef{ServerID: req.ServerID, Name: name, ContainerID: req.ContainerID})
	if it.Name != "" {
		setAuditDetail(w, afterRestoreAudit(it))
	}
	if err != nil {
		rt.writeAfterRestoreError(w, "api: remove container after restore failed", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "removed"})
}

// handleFinishAfterRestore closes the review, so normal clean up starts again. It is refused while a
// container is undecided, a server did not answer, or the list changed since it was shown.
func (rt *Router) handleFinishAfterRestore(w http.ResponseWriter, r *http.Request) {
	if !rt.afterRestoreCaller(w, r) {
		return
	}
	var req afterRestoreDoneRequest
	if !decodeReq(w, r, &req) {
		return
	}
	rev, err := rt.orphanReaper.Finish(r.Context(), req.ReviewID, rt.actorLabel(r))
	if err != nil {
		rt.writeAfterRestoreError(w, "api: close after restore review failed", err)
		return
	}
	writeJSON(w, http.StatusOK, rev)
}

// doctorCheckAfterRestore warns while a restore holds clean up back, or disk fills without a reason in sight.
func (rt *Router) doctorCheckAfterRestore(ctx context.Context) doctorCheckResource {
	res := doctorCheckResource{Code: "after_restore", Name: "Review after a restore", Status: doctorStatusOK, Message: "no restore is waiting for a review"}
	// AskNow agrees with the review page, also when a server that joined later reopened it.
	if why := rt.orphanReaper.AskNow(ctx).Held; why != "" {
		res.Status, res.Message = doctorStatusWarn, why
		res.Fix = "open Settings, Containers and decide on each container, or run levelrail-cli containers after-restore list"
	}
	return res
}
