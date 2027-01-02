package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	maxCloneAppBody  = 16 << 10
	msgCloneDataPerm = "copying volume data requires write:sensitive"
)

type cloneDataVolume struct{ logical, src, newLogical, dst string }

type cloneDataPlan struct {
	volumes []cloneDataVolume
	runtime backup.TransferRuntime
	nodeID  string
	saver   suspendedServiceSaver
	release func()
}

// done frees the import reservation; safe on a nil plan and when called twice.
func (p *cloneDataPlan) done() {
	// ref: 3180c367b1a3
	if p != nil && p.release != nil {
		p.release()
		p.release = nil
	}
}

// ownedVolumeNames lists the logical names of the volumes svc owns itself;
// a sibling's shared volume is never copied.
func ownedVolumeNames(svc store.DesiredService) []string {
	out := []string{}
	for _, v := range svc.Volumes {
		if v.Owner == "" || v.Owner == svc.Name {
			out = append(out, strings.TrimPrefix(v.Name, store.ServiceVolumeName(svc.Name, "")))
		}
	}
	return out
}

// authorizeCloneData applies the volume export and import ability to the source,
// the target environment and any access rule naming the new app.
func (rt *Router) authorizeCloneData(w http.ResponseWriter, r *http.Request, name string, req cloneAppRequest) bool {
	if !rt.authorizeRefs(w, r, AbilityWriteSensitive, notFoundAs(http.StatusForbidden, msgCloneDataPerm), appRef(name), environmentRef(req.EnvironmentID)) {
		return false
	}
	c, err := rt.newRefCaller(r)
	if err != nil {
		rt.internalError(w, "api: clone app: resolve caller failed", err)
		return false
	}
	if matched, allowed := evaluatePolicies(c.policies, AbilityWriteSensitive, "app:"+req.NewName); matched && !allowed {
		writeError(w, http.StatusForbidden, msgCloneDataPerm)
		return false
	}
	return true
}

// planCloneData refuses every copy that volume export or import would refuse,
// before the clone exists. A nil plan with true means there is nothing to copy.
func (rt *Router) planCloneData(w http.ResponseWriter, r *http.Request, source, clone store.DesiredService, envID string) (*cloneDataPlan, bool) {
	plan := &cloneDataPlan{nodeID: source.NodeID}
	for i, v := range source.Volumes {
		if v.Owner != "" && v.Owner != source.Name {
			continue
		}
		dst := clone.Volumes[i].Name
		// The copy must only ever write to a volume of the clone's own.
		isSource := slices.ContainsFunc(source.Volumes, func(s store.ServiceVolume) bool { return s.Name == dst })
		logical, owned := strings.CutPrefix(v.Name, store.ServiceVolumeName(source.Name, ""))
		newLogical, ownDst := strings.CutPrefix(dst, store.ServiceVolumeName(clone.Name, ""))
		if isSource || !owned || !ownDst {
			writeError(w, http.StatusConflict, "this app's volume names do not allow a data copy")
			return nil, false
		}
		plan.volumes = append(plan.volumes, cloneDataVolume{logical: logical, src: v.Name, newLogical: newLogical, dst: dst})
	}
	if len(plan.volumes) == 0 {
		return nil, true
	}
	if rt.refuseK8sTargetLocalAction(w, r, source.Name, "copy its data") || rt.refuseIfProtectedEnvironment(w, r, source.Name, hintVolumeDataProtected) {
		return nil, false
	}
	if envID != "" {
		env, err := rt.environments.GetEnvironment(r.Context(), envID)
		if err != nil {
			rt.internalError(w, "api: clone app: load environment failed", err)
			return nil, false
		}
		if env.Protected && rt.deployNeedsApproval(r.Context(), env) {
			writeError(w, http.StatusConflict, approvalStateText(env)+hintVolumeDataProtected)
			return nil, false
		}
	}
	saver, canSave := rt.apps.(suspendedServiceSaver)
	if rt.execRuntime == nil || !canSave {
		writeError(w, http.StatusNotImplemented, "volume transfers are not configured on this control plane")
		return nil, false
	}
	plan.saver = saver
	if !rt.authorizeRefs(w, r, AbilityWrite, notFoundAs(http.StatusForbidden, "copying volume data places the clone on the source's node, which you cannot write to"), nodeRef(source.NodeID)) {
		return nil, false
	}
	for _, v := range plan.volumes {
		if msg, err := rt.volumeOwnerProblem(r.Context(), source, v.src); err != nil {
			rt.internalError(w, "api: clone app: volume owner check failed", err, slog.String("name", source.Name))
			return nil, false
		} else if msg != "" {
			writeError(w, http.StatusConflict, msg)
			return nil, false
		}
		if protected, err := rt.volumeProtectedPaths(r.Context(), v.src); err != nil {
			rt.internalError(w, "api: clone app: protected path check failed", err, slog.String("name", source.Name))
			return nil, false
		} else if protected != nil {
			writeError(w, http.StatusForbidden, msgVolumePathProtected)
			return nil, false
		}
	}
	runtime, err := rt.execRuntime(source.NodeID)
	if err != nil {
		rt.logger.Error("api: clone app: resolve node runtime failed", slog.String("error", err.Error()), slog.String("node_id", source.NodeID))
		writeError(w, http.StatusBadGateway, "the node holding the volumes is not currently reachable")
		return nil, false
	}
	plan.runtime = runtime
	release, err := rt.reserveCloneVolumes(r.Context(), clone.Name, plan.volumes)
	if err != nil {
		status, msg := importErrorStatus(err)
		writeError(w, status, msg)
		return nil, false
	}
	plan.release = release
	return plan, true
}

// reserveCloneVolumes reserves every destination volume, which also blocks the
// clone's start. The limit grows by our own holds, so a clone needs one free slot.
func (rt *Router) reserveCloneVolumes(ctx context.Context, app string, volumes []cloneDataVolume) (func(), error) {
	limit := rt.runtimeSettings.Limit(ctx, runtimesettings.KeyVolumesTransferMaxConcurrent)
	spoolDir := rt.transferSpoolDir(ctx)
	releases := make([]func(), 0, len(volumes))
	releaseAll := func() {
		for _, release := range releases {
			release()
		}
	}
	for i, v := range volumes {
		release, err := rt.volumeTransfers.beginImport(app, v.dst, limit+i, spoolDir)
		if err != nil {
			releaseAll()
			return nil, err
		}
		releases = append(releases, release)
	}
	return releaseAll, nil
}

// saveClone stores the clone, stopped when data is still to be copied into it.
// Insert-only: a clone must never overwrite an app that took the name meanwhile.
func (rt *Router) saveClone(ctx context.Context, clone store.DesiredService, data *cloneDataPlan) error {
	if data == nil {
		return insertedSaver(rt.apps, false, rt.apps.SaveDesiredService)(ctx, clone)
	}
	if err := insertedSaver(rt.apps, true, data.saver.SaveSuspendedDesiredService)(ctx, clone); err != nil {
		return err
	}
	if data.nodeID == "" {
		return nil
	}
	if err := rt.apps.UpdateServiceNode(ctx, clone.Name, data.nodeID); err != nil {
		rt.rollbackNewClone(ctx, clone.Name)
		return fmt.Errorf("place clone on the source node: %w", err)
	}
	return nil
}

// rollbackNewClone is rollbackClone for a caller that still holds the name lock.
func (rt *Router) rollbackNewClone(reqCtx context.Context, name string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(reqCtx), cloneRollbackTimeout)
	defer cancel()
	if err := rt.apps.DeleteDesiredService(ctx, name); err != nil && !errors.Is(err, store.ErrServiceNotFound) {
		rt.logger.Error("api: clone app: roll back failed", slog.String("error", err.Error()), slog.String("new_name", name))
	}
}

// copyCloneData streams each source volume, mounted read only, into the clone's
// and then starts the clone, whose target is made. A failure leaves it stopped. false means a response was written.
func (rt *Router) copyCloneData(w http.ResponseWriter, r *http.Request, source store.DesiredService, newName, made string, plan *cloneDataPlan) bool {
	// Same check the import route makes, now that the new app exists.
	if !rt.authorizeRefs(w, r, AbilityWriteSensitive, notFoundAs(http.StatusForbidden, msgCloneDataPerm+" on the new app"), appRef(newName)) {
		rt.rollbackCloneOf(r.Context(), newName, "", made)
		return false
	}
	for _, v := range plan.volumes {
		if err := rt.copyCloneVolume(r, source, newName, plan.runtime, v); err != nil {
			status, msg := importErrorStatus(err)
			reason := fmt.Sprintf("app %q was created and left stopped: copying volume %q failed: %s", newName, v.logical, msg)
			rt.logger.Error("api: clone app: copy volume failed", slog.String("error", err.Error()), slog.String("new_name", newName), slog.String("volume", v.logical))
			// The copy often fails because the request was canceled; the event must still land.
			rt.recordAppEvent(r.WithContext(context.WithoutCancel(r.Context())), store.AppEvent{AppName: newName, Kind: store.AppEventSuspend, Title: "Data copy failed", Detail: reason})
			writeError(w, status, reason)
			return false
		}
	}
	plan.done()
	// Another import may have claimed the clone while it was still stopped.
	if err := backup.CheckNoImport(newName); err != nil {
		writeError(w, http.StatusConflict, fmt.Sprintf("app %q was created and left stopped: another import is running for it", newName))
		return false
	}
	if err := rt.apps.UpdateServiceSuspended(r.Context(), newName, false); err != nil {
		rt.internalError(w, "api: clone app: data copied but the start failed", err, slog.String("new_name", newName))
		return false
	}
	return true
}

func (rt *Router) copyCloneVolume(r *http.Request, source store.DesiredService, newName string, runtime backup.TransferRuntime, v cloneDataVolume) (err error) {
	maxBytes, timeout := rt.transferLimits(r.Context())
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()

	transfer := &backup.VolumeTransfer{Runtime: runtime}
	stream, err := transfer.Export(ctx, v.src, maxBytes)
	if err != nil {
		rt.auditVolumeTransfer(r, AuditActionVolumeExport, source.Name, v.logical, backup.TransferStats{}, http.StatusBadGateway)
		return err
	}
	var stats backup.TransferStats
	defer func() {
		_ = stream.Close()
		status := http.StatusOK
		if err != nil {
			status, _ = importErrorStatus(err)
		}
		rt.auditVolumeTransfer(r, AuditActionVolumeExport, source.Name, v.logical, backup.TransferStats{Bytes: stream.Bytes()}, status)
		rt.auditVolumeTransfer(r, AuditActionVolumeImport, newName, v.newLogical, stats, status)
	}()
	stats, err = transfer.Import(ctx, v.dst, stream, backup.ImportOptions{
		MaxBytes: maxBytes, SpoolDir: rt.transferSpoolDir(ctx), RuntimeUser: source.User,
		BeforeMount: func(ctx context.Context) error {
			// A failed export can still end in a readable archive, so drain it first.
			if _, derr := io.Copy(io.Discard, stream); derr != nil {
				return fmt.Errorf("export volume: %w", derr)
			}
			return rt.recheckImportTarget(ctx, newName, v.newLogical, v.dst)
		},
	})
	return err
}
