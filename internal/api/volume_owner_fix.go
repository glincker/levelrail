package api

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/docker"
)

// AuditActionVolumeChown records a volume's files changing owner.
const AuditActionVolumeChown = "volume.chown"

const maxOwnerID = 2147483647

type volumeOwnerResource struct {
	App          string `json:"app"`
	Volume       string `json:"volume"`
	UID          int    `json:"uid"`
	GID          int    `json:"gid"`
	Files        int64  `json:"files"`
	Truncated    bool   `json:"files_truncated,omitempty"`
	TargetUID    int    `json:"target_uid"`
	TargetGID    int    `json:"target_gid"`
	NeedsChange  bool   `json:"needs_change"`
	Applied      bool   `json:"applied"`
	PreviousUID  int    `json:"previous_uid"`
	PreviousGID  int    `json:"previous_gid"`
	RestartError string `json:"restart_error,omitempty"`
	// MixedOwners is true when undo could only give every file back to one owner.
	MixedOwners bool `json:"mixed_owners,omitempty"`
}

type volumeOwnerRequest struct {
	UID     *int `json:"uid,omitempty"`
	GID     *int `json:"gid,omitempty"`
	Confirm bool `json:"confirm"`
	// AllowMixed accepts that the owners of a volume with several cannot be restored.
	AllowMixed bool `json:"allow_mixed,omitempty"`
}

type volumeOwnerTarget struct {
	app, volume, docker, image string
	chowner                    docker.VolumeChowner
}

func (rt *Router) loadVolumeOwnerTarget(w http.ResponseWriter, r *http.Request) (volumeOwnerTarget, bool) {
	// ref: 46545f89ece1
	app, vol := r.PathValue("name"), r.PathValue("volume")
	dockerVolume, ok := rt.loadServiceVolume(w, r, app, vol, "api: volume owner: load service failed")
	if !ok {
		return volumeOwnerTarget{}, false
	}
	svc, err := rt.apps.GetDesiredService(r.Context(), app)
	if err != nil {
		rt.internalError(w, "api: volume owner: load app failed", err, slog.String("name", app))
		return volumeOwnerTarget{}, false
	}
	if msg, err := rt.volumeOwnerProblem(r.Context(), *svc, dockerVolume); err != nil {
		rt.internalError(w, "api: volume owner: owner check failed", err, slog.String("name", app))
		return volumeOwnerTarget{}, false
	} else if msg != "" {
		writeError(w, http.StatusConflict, msg)
		return volumeOwnerTarget{}, false
	}
	if rt.execRuntime == nil {
		writeError(w, http.StatusNotImplemented, "volume ownership is not configured on this control plane")
		return volumeOwnerTarget{}, false
	}
	runtime, err := rt.execRuntime(svc.NodeID)
	if err != nil {
		writeError(w, http.StatusBadGateway, "the app's node is not reachable")
		return volumeOwnerTarget{}, false
	}
	chowner, ok := runtime.(docker.VolumeChowner)
	if !ok {
		writeError(w, http.StatusNotImplemented, "changing volume owners is only supported on the control plane server")
		return volumeOwnerTarget{}, false
	}
	return volumeOwnerTarget{app: app, volume: vol, docker: dockerVolume, image: svc.Image, chowner: chowner}, true
}

// planVolumeOwner reads the current owner and the owner the app's image runs as.
func planVolumeOwner(ctx context.Context, t volumeOwnerTarget, uid, gid *int) (volumeOwnerResource, error) {
	cur, err := t.chowner.VolumeOwnership(ctx, t.docker)
	if err != nil {
		return volumeOwnerResource{}, err
	}
	res := volumeOwnerResource{
		App: t.app, Volume: t.volume, UID: cur.UID, GID: cur.GID, Files: cur.Files, Truncated: cur.Truncated,
		PreviousUID: cur.UID, PreviousGID: cur.GID, MixedOwners: cur.Mixed,
	}
	if uid != nil && gid != nil {
		res.TargetUID, res.TargetGID = *uid, *gid
	} else {
		u, g, err := t.chowner.ImageRunUser(ctx, t.image)
		if err != nil {
			return volumeOwnerResource{}, err
		}
		res.TargetUID, res.TargetGID = u, g
	}
	res.NeedsChange = res.TargetUID != cur.UID || res.TargetGID != cur.GID
	return res, nil
}

// handleVolumeOwnerPreview handles GET /api/v1/apps/{name}/volumes/{volume}/owner and changes nothing.
func (rt *Router) handleVolumeOwnerPreview(w http.ResponseWriter, r *http.Request) {
	t, ok := rt.loadVolumeOwnerTarget(w, r)
	if !ok {
		return
	}
	res, err := planVolumeOwner(r.Context(), t, nil, nil)
	if err != nil {
		rt.internalError(w, "api: volume owner: preview failed", err, slog.String("name", t.app))
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// handleVolumeOwnerApply handles POST on the same path: stop, chown, start again.
func (rt *Router) handleVolumeOwnerApply(w http.ResponseWriter, r *http.Request) {
	t, ok := rt.loadVolumeOwnerTarget(w, r)
	if !ok {
		return
	}
	var req volumeOwnerRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if !req.Confirm {
		writeError(w, http.StatusBadRequest, "confirm is required: preview first, then apply with confirm true")
		return
	}
	if (req.UID == nil) != (req.GID == nil) || (req.UID != nil && (*req.UID < 0 || *req.UID > maxOwnerID || *req.GID < 0 || *req.GID > maxOwnerID)) {
		writeError(w, http.StatusBadRequest, "uid and gid must be given together and be non negative")
		return
	}
	if rt.refuseIfProtected(w, r, t.app) || rt.refuseIfProtectedEnvironment(w, r, t.app, hintVolumeDataProtected) {
		return
	}
	if protected, err := rt.volumeProtectedPaths(r.Context(), t.docker); err != nil {
		rt.internalError(w, "api: volume owner: protected path check failed", err, slog.String("name", t.app))
		return
	} else if protected != nil {
		writeError(w, http.StatusForbidden, msgVolumePathProtected)
		return
	}
	if rt.volumeTransfers.importing(t.app) {
		writeError(w, http.StatusConflict, "a volume import is running for this app: wait for it to finish")
		return
	}
	if rt.refuseVolumeWork(r.Context(), w, t.app) {
		return
	}
	res, err := planVolumeOwner(r.Context(), t, req.UID, req.GID)
	if err != nil {
		rt.internalError(w, "api: volume owner: plan failed", err, slog.String("name", t.app))
		return
	}
	if !res.NeedsChange {
		writeJSON(w, http.StatusOK, res)
		return
	}
	if res.MixedOwners && !req.AllowMixed {
		writeCodedError(w, http.StatusConflict, "mixed_owners",
			"files in this volume have different owners, and undo could not restore them; send allow_mixed (CLI: --allow-mixed) to give every file one owner anyway")
		return
	}
	ctx := context.WithoutCancel(r.Context())
	resume, err := rt.stopAppForRestore(ctx, t.app)
	if err != nil {
		rt.internalError(w, "api: volume owner: stop app failed", err, slog.String("name", t.app))
		return
	}
	chownErr := t.chowner.ChownVolumeTree(ctx, t.docker, res.TargetUID, res.TargetGID)
	startErr := resume(ctx)
	status := http.StatusOK
	if chownErr != nil {
		status = http.StatusBadGateway
	}
	rt.auditVolumeTransfer(r, AuditActionVolumeChown, t.app, t.volume, backup.TransferStats{}, status)
	if startErr != nil {
		rt.logger.Error("api: volume owner: start app failed", slog.String("error", startErr.Error()), slog.String("name", t.app))
		res.RestartError = "the app could not be started again, start it from the app page"
	}
	if chownErr != nil {
		rt.internalError(w, "api: volume owner: chown failed", chownErr, slog.String("name", t.app))
		return
	}
	res.Applied = true
	writeJSON(w, http.StatusOK, res)
}
