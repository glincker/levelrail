package api

import (
	"context"
	"crypto/hmac"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// While an app is held, its stopped container can be the only place its files exist. The hold ends in one of three ways:
// forward: the compared copy is saved as volumes and the old container is removed;
// back: the old container runs again and is still the wanted one;
// given up: a person starts the app without the files. Anything else keeps the hold and the volumes.

const (
	keepRecoverFirstWait = 5 * time.Second
	keepRecoverWaitMax   = 5 * time.Minute
	keepStuckText        = "The app is held stopped by an unfinished file copy. Try again to finish or undo it."
)

// errKeepSaved means the volumes are part of the app already, so only going forward is safe.
var errKeepSaved = errors.New("the files are saved on their volumes")

// keepNeedsPerson is a stop with a text for the user.
type keepNeedsPerson struct {
	msg    string
	giveUp bool
	// again says that a later attempt may still work, so the background goes on.
	again bool
	// suspended says that the next attempt makes sense once the app is started.
	suspended bool
	cause     error
}

func (e *keepNeedsPerson) Error() string {
	if e.cause != nil {
		return e.cause.Error()
	}
	return e.msg
}

func (e *keepNeedsPerson) Unwrap() error { return e.cause }

// heldKeep is one held app. Its methods need the app name lock.
type heldKeep struct {
	rt      *Router
	holder  mailHolder
	runtime docker.Runtime
	app     string
	hold    store.KeepFilesHold
	// value is the hold as stored, "" before the first replace.
	value string
}

func (rt *Router) heldKeepOf(svc store.DesiredService) (*heldKeep, error) {
	// ref: 049ec6251a4e
	hold, ok := store.ParseKeepFilesHold(svc)
	if !ok {
		return nil, &keepNeedsPerson{giveUp: true, msg: "The record of this copy cannot be read, so the app stays stopped. Look for an older container and for new volumes of this app before you start it without the files."}
	}
	holder, ok := rt.apps.(mailHolder)
	if !ok || rt.execRuntime == nil {
		return nil, errors.New("container access is not configured")
	}
	runtime, err := rt.execRuntime(svc.NodeID)
	if err != nil {
		return nil, fmt.Errorf("resolve runtime: %w", err)
	}
	return &heldKeep{rt: rt, holder: holder, runtime: runtime, app: svc.Name, hold: hold, value: svc.MaintenanceHold}, nil
}

func (h *heldKeep) ours(v store.ServiceVolume) bool {
	return slices.ContainsFunc(h.hold.Volumes, func(o store.ServiceVolume) bool { return o.Name == v.Name })
}

func (h *heldKeep) savedIn(svc store.DesiredService) bool {
	return slices.ContainsFunc(svc.Volumes, h.ours)
}

func (h *heldKeep) volumeText() string {
	names := make([]string, 0, len(h.hold.Volumes))
	for _, v := range h.hold.Volumes {
		names = append(names, v.Name)
	}
	return strings.Join(names, ", ")
}

// copyText says where a copy is, and only names volumes that exist: a run can end before it made any.
func (h *heldKeep) copyText(ctx context.Context) string {
	var found, unsure []string
	for _, v := range h.hold.Volumes {
		exists, err := h.rt.keepVolumeExists(ctx, v.Name)
		switch {
		case err != nil:
			unsure = append(unsure, v.Name)
		case exists:
			found = append(found, v.Name)
		}
	}
	switch {
	case len(found) > 0 && len(unsure) > 0:
		return "What was copied, maybe not all of it, is on volume " + strings.Join(found, ", ") + ". Volume " + strings.Join(unsure, ", ") + " could not be checked."
	case len(found) > 0:
		return "What was copied, maybe not all of it, is on volume " + strings.Join(found, ", ") + "."
	case len(unsure) > 0:
		return "Whether anything was copied to volume " + strings.Join(unsure, ", ") + " could not be checked."
	}
	return "No copy exists on a volume."
}

// stuckText is for an error without a text of its own. It looks at what is there instead of assuming it.
func (h *heldKeep) stuckText(ctx context.Context) string {
	old, err := h.old(ctx)
	container := "The old container " + h.hold.Container + " is still there with its files. "
	switch {
	case err != nil:
		container = "The old container " + h.hold.Container + " could not be checked. "
	case !old.present:
		container = "The old container " + h.hold.Container + " is gone. "
	}
	return container + h.copyText(ctx) + " " + keepStuckText
}

// current reads the app and fails when this hold is no longer the one that is set.
func (h *heldKeep) current(ctx context.Context) (*store.DesiredService, error) {
	svc, err := h.rt.apps.GetDesiredService(ctx, h.app)
	if errors.Is(err, store.ErrServiceNotFound) {
		return nil, &keepNeedsPerson{msg: "The app was deleted meanwhile. " + h.copyText(ctx)}
	}
	if err != nil {
		return nil, fmt.Errorf("read the app: %w", err)
	}
	if svc.MaintenanceHold != h.value {
		return nil, &keepNeedsPerson{msg: "The app is no longer held by this copy, so nothing was started or removed. " + h.copyText(ctx)}
	}
	return svc, nil
}

func (h *heldKeep) replace(ctx context.Context, next store.KeepFilesHold) error {
	value, err := next.Value()
	if err != nil {
		return err
	}
	if _, err := h.current(ctx); err != nil {
		return err
	}
	if err := h.holder.UpdateServiceMaintenanceHold(ctx, h.app, value); err != nil {
		return fmt.Errorf("write the hold: %w", err)
	}
	h.hold, h.value = next, value
	return nil
}

func (h *heldKeep) release(ctx context.Context) error {
	if _, err := h.current(ctx); err != nil {
		return err
	}
	if err := h.holder.UpdateServiceMaintenanceHold(ctx, h.app, ""); err != nil {
		return fmt.Errorf("release the app: %w", err)
	}
	return nil
}

type oldContainer struct {
	present, running bool
	// ran means it was started again after the hold was set, so it may hold newer files than the copy.
	ran bool
}

func (h *heldKeep) old(ctx context.Context) (oldContainer, error) {
	listed, err := h.listed(ctx)
	if err != nil || !listed {
		return oldContainer{}, err
	}
	inspector, ok := h.rt.containers.(docker.ContainerDataInspector)
	if !ok {
		return oldContainer{}, errors.New("the container cannot be read")
	}
	info, err := inspector.ContainerDataInfo(ctx, h.hold.ContainerID)
	if err != nil {
		// It may have been removed right after it was listed.
		if listed, again := h.listed(ctx); again == nil && !listed {
			return oldContainer{}, nil
		}
		return oldContainer{}, fmt.Errorf("read the container: %w", err)
	}
	return oldContainer{present: true, running: info.Running, ran: !info.Started.Equal(h.hold.Started)}, nil
}

func (h *heldKeep) listed(ctx context.Context) (bool, error) {
	states, err := h.runtime.ListByPrefix(ctx, h.app+"-")
	if err != nil {
		return false, fmt.Errorf("list containers: %w", err)
	}
	return slices.ContainsFunc(states, func(c docker.ContainerState) bool { return c.ID == h.hold.ContainerID }), nil
}

// untouched fails unless the container is still stopped since this run stopped it.
func (h *heldKeep) untouched(ctx context.Context, mayBeGone bool) error {
	old, err := h.old(ctx)
	switch {
	case err != nil:
		return err
	case !old.present && !mayBeGone:
		return errors.New("the container is gone")
	case old.running || old.ran:
		return errors.New("the container was started during the copy, so it may hold newer files")
	}
	return nil
}

type keepWay int

const (
	// keepWayNone: neither way is safe, a person has to choose.
	keepWayNone keepWay = iota
	keepWayForward
	keepWayBack
	// keepWaySuspended: going back would start an app that is set to stopped.
	keepWaySuspended
)

// decide picks the way out for svc as it is now.
func (h *heldKeep) decide(ctx context.Context, svc store.DesiredService) (keepWay, oldContainer, error) {
	old, err := h.old(ctx)
	if err != nil {
		return keepWayNone, old, err
	}
	if (h.hold.Copied || h.savedIn(svc)) && !old.running && !old.ran {
		usable, err := h.volumesUsable(ctx, svc)
		if err != nil {
			return keepWayNone, old, err
		}
		if usable {
			return keepWayForward, old, nil
		}
	}
	switch {
	case !old.present || unsavedRelease(svc) != h.hold.Container:
		// Releasing the hold now would replace the old container, or start the app with empty folders.
		return keepWayNone, old, nil
	case svc.Suspended:
		return keepWaySuspended, old, nil
	}
	return keepWayBack, old, nil
}

func (h *heldKeep) volumesUsable(ctx context.Context, svc store.DesiredService) (bool, error) {
	for _, v := range h.hold.Volumes {
		exists, err := h.rt.keepVolumeExists(ctx, v.Name)
		if err != nil {
			return false, fmt.Errorf("check volume %s: %w", v.Name, err)
		}
		if !exists || keepPathMounted(svc, v) {
			return false, nil
		}
	}
	return true, nil
}

func (h *heldKeep) stop(ctx context.Context, way keepWay, old oldContainer, svc store.DesiredService) error {
	name := h.hold.Container
	where := h.copyText(ctx)
	if h.savedIn(svc) {
		where += " Volume " + h.volumeText() + " is part of the app already, so the app would start with what is on it."
	}
	switch {
	case way == keepWaySuspended:
		return &keepNeedsPerson{suspended: true, msg: "The app is set to stopped, so its old container " + name + " was not started. Start the app: the copy is then finished or undone by itself."}
	case old.present:
		return &keepNeedsPerson{giveUp: true, msg: "The app was changed while its files were copied, so its old container " + name + " cannot go on. It still holds the files. " + where + " Copy what you need out of the container, then start the app without the files."}
	}
	return &keepNeedsPerson{giveUp: true, msg: "The old container " + name + " is gone and the copy was not finished. " + where + " If a volume is named here, look at it before you start the app without the files."}
}

// settle takes the way out that loses nothing. kept reports that the files are on their volumes.
func (h *heldKeep) settle(ctx context.Context) (kept bool, err error) {
	svc, err := h.current(ctx)
	if err != nil {
		return false, err
	}
	way, old, err := h.decide(ctx, *svc)
	if err != nil {
		return false, err
	}
	switch way {
	case keepWayForward:
		if err := h.forward(ctx, *svc); err != nil {
			return false, err
		}
		return true, h.finish(ctx)
	case keepWayBack:
		return false, h.back(ctx, *svc, old)
	default:
		return false, h.stop(ctx, way, old, *svc)
	}
}

// undo is settle for a live run that failed: it never goes forward, because a check has just refused that.
func (h *heldKeep) undo(ctx context.Context) error {
	svc, err := h.current(ctx)
	if err != nil {
		return err
	}
	if h.savedIn(*svc) {
		return errKeepSaved
	}
	unsure := *h
	unsure.hold.Copied = false
	way, old, err := unsure.decide(ctx, *svc)
	if err != nil {
		return err
	}
	if way != keepWayBack {
		return h.stop(ctx, way, old, *svc)
	}
	return h.back(ctx, *svc, old)
}

// cannotStart covers an old container that may never start again. It is tried on, but a person must not wait for that.
func (h *heldKeep) cannotStart(ctx context.Context, cause error) error {
	return &keepNeedsPerson{giveUp: true, again: true, cause: cause, msg: "The old container " + h.hold.Container + " could not be started again. As long as it exists it holds the files. " + h.copyText(ctx) + " The start is tried again by itself. If it never works, copy what you need out of the container, then start the app without the files."}
}

// cannotSave covers released settings that may never be readable again.
func (h *heldKeep) cannotSave(cause error) error {
	return &keepNeedsPerson{giveUp: true, again: true, cause: cause, msg: "The settings the app runs with could not be changed, so it cannot be started with volume " + h.volumeText() + " yet. The files of the old container " + h.hold.Container + " are on that volume. This is tried again by itself. If it never works, end the hold and start the app without waiting for it."}
}

// forward saves the volumes, also in the released copy of the settings, and asks for a new container.
func (h *heldKeep) forward(ctx context.Context, svc store.DesiredService) error {
	next := withVolumes(svc.Volumes, h.hold.Volumes)
	if len(next) != len(svc.Volumes) {
		if err := h.rt.apps.UpdateServiceVolumes(ctx, h.app, next); err != nil {
			return fmt.Errorf("save the volumes: %w", err)
		}
	}
	err := h.rt.editReleased(ctx, h.app, func(s *store.ReleasedSettings) bool {
		all := withVolumes(s.Volumes, h.hold.Volumes)
		changed := len(all) != len(s.Volumes)
		s.Volumes = all
		return changed
	})
	if err != nil {
		return h.cannotSave(errors.Join(fmt.Errorf("save the volumes for the running version: %w", err), h.dropVolumes(ctx)))
	}
	if err := h.rt.restartKeepingPending(ctx, h.app); err != nil {
		return h.cannotSave(errors.Join(fmt.Errorf("restart the app: %w", err), h.dropVolumes(ctx)))
	}
	return nil
}

func withVolumes(have, add []store.ServiceVolume) []store.ServiceVolume {
	out := slices.Clone(have)
	for _, v := range add {
		if !slices.ContainsFunc(out, func(o store.ServiceVolume) bool { return o.Name == v.Name }) {
			out = append(out, v)
		}
	}
	return out
}

// dropVolumes takes the volumes out of the app again. The volumes themselves stay.
func (h *heldKeep) dropVolumes(ctx context.Context) error {
	err := h.rt.editReleased(ctx, h.app, func(s *store.ReleasedSettings) bool {
		before := len(s.Volumes)
		s.Volumes = slices.DeleteFunc(slices.Clone(s.Volumes), h.ours)
		return len(s.Volumes) != before
	})
	if err != nil {
		return fmt.Errorf("undo the saved volumes for the running version: %w", err)
	}
	svc, err := h.current(ctx)
	if err != nil {
		return err
	}
	if !h.savedIn(*svc) {
		return nil
	}
	if err := h.rt.apps.UpdateServiceVolumes(ctx, h.app, slices.DeleteFunc(slices.Clone(svc.Volumes), h.ours)); err != nil {
		return fmt.Errorf("undo the saved volumes: %w", err)
	}
	return nil
}

// finish removes the old container before the hold ends: the reconciler may otherwise start it again when the new
// one is not ready, without the volumes, and what it writes then would be lost.
func (h *heldKeep) finish(ctx context.Context) error {
	if err := h.untouched(ctx, true); err != nil {
		return err
	}
	old, err := h.old(ctx)
	if err != nil {
		return err
	}
	if old.present {
		if err := h.runtime.Remove(ctx, h.hold.ContainerID, false); err != nil {
			if now, lookErr := h.old(ctx); lookErr != nil || now.present {
				return fmt.Errorf("remove the old container: %w", err)
			}
		}
	}
	return h.release(ctx)
}

// back starts the old container. The volumes leave the app and the copy counts as outdated before it can write.
func (h *heldKeep) back(ctx context.Context, svc store.DesiredService, old oldContainer) error {
	if h.hold.Copied {
		next := h.hold
		next.Copied = false
		if err := h.replace(ctx, next); err != nil {
			return err
		}
	}
	if h.savedIn(svc) {
		if err := h.dropVolumes(ctx); err != nil {
			return h.cannotStart(ctx, err)
		}
	}
	if !old.running {
		if err := h.runtime.Start(ctx, h.hold.ContainerID); err != nil {
			// Somebody may have removed it since it was last seen, then there is nothing left to start.
			if now, lookErr := h.old(ctx); lookErr == nil && !now.present {
				return h.gone(ctx)
			}
			return h.cannotStart(ctx, fmt.Errorf("start the old container: %w", err))
		}
		now, err := h.old(ctx)
		if err != nil {
			return err
		}
		if !now.present {
			return h.gone(ctx)
		}
		if !now.running {
			return h.cannotStart(ctx, errors.New("the old container stopped again right after its start"))
		}
	}
	return h.release(ctx)
}

// gone is stop for an old container that was removed while it was about to start.
func (h *heldKeep) gone(ctx context.Context) error {
	svc, err := h.current(ctx)
	if err != nil {
		return err
	}
	return h.stop(ctx, keepWayNone, oldContainer{}, *svc)
}

// giveUp tries once more to keep the files and ends the hold when that fails. state and msg say what became of the app.
func (h *heldKeep) giveUp(ctx context.Context) (state, msg string, err error) {
	svc, err := h.current(ctx)
	if err != nil {
		return "", "", err
	}
	way, old, err := h.decide(ctx, *svc)
	if err != nil {
		return "", "", err
	}
	switch way {
	case keepWaySuspended:
		return "", "", h.stop(ctx, way, old, *svc)
	case keepWayForward:
		if err = h.forward(ctx, *svc); err == nil {
			return unsavedDone, "The copy was finished after all, the files are on volume " + h.volumeText() + ".", h.finish(ctx)
		}
	case keepWayBack:
		if err = h.back(ctx, *svc, old); err == nil {
			return unsavedFailed, "The old container could be started after all, the app runs as before.", nil
		}
	}
	var stop *keepNeedsPerson
	if err != nil && (!errors.As(err, &stop) || !stop.giveUp) {
		return "", "", err
	}
	return h.letGo(ctx, way)
}

// letGo ends the hold. The app goes on with the old container when that is still the wanted one, else with the
// compared copy. A saved copy never stays in an app whose old container may write on.
func (h *heldKeep) letGo(ctx context.Context, way keepWay) (state, msg string, err error) {
	svc, err := h.current(ctx)
	if err != nil {
		return "", "", err
	}
	old, err := h.old(ctx)
	if err != nil {
		return "", "", err
	}
	next := svc.Volumes
	goesOn := old.present && unsavedRelease(*svc) == h.hold.Container
	switch {
	case goesOn:
		next = slices.DeleteFunc(slices.Clone(svc.Volumes), h.ours)
	case way == keepWayForward:
		next = withVolumes(svc.Volumes, h.hold.Volumes)
	}
	if len(next) != len(svc.Volumes) {
		if err := h.rt.apps.UpdateServiceVolumes(ctx, h.app, next); err != nil {
			return "", "", fmt.Errorf("update the volumes: %w", err)
		}
	}
	if way == keepWayForward && !goesOn && old.present && !old.running && !old.ran {
		// Same reason as in finish. The compared copy has everything this container holds.
		if err := h.runtime.Remove(ctx, h.hold.ContainerID, false); err != nil {
			h.rt.logger.Warn("api: keep files: remove old container failed", slog.String("name", h.app), slog.String("error", err.Error()))
		}
	}
	if err := h.release(ctx); err != nil {
		return "", "", err
	}
	switch {
	case goesOn:
		msg = "The hold was ended. The app goes on with its old container " + h.hold.Container + " if that can start, and the next deploy or restart deletes the files in it. " + h.copyText(ctx)
	case slices.ContainsFunc(next, h.ours):
		msg = "The app was started with the copy on volume " + h.volumeText() + "."
	default:
		msg = "The app was started without the files of its old container. " + h.copyText(ctx)
	}
	return unsavedGivenUp, msg, nil
}

// heldRunFolders shows which folder goes to which volume when the run's own record is gone.
func heldRunFolders(svc store.DesiredService) []keepFolder {
	out := []keepFolder{}
	hold, _ := store.ParseKeepFilesHold(svc)
	for _, v := range hold.Volumes {
		out = append(out, keepFolder{Path: v.ContainerPath, Volume: strings.TrimPrefix(v.Name, store.ServiceVolumeName(svc.Name, ""))})
	}
	return out
}

// unsavedRunView is the run a client sees. The hold itself decides whether the app is stopped, so a way out is
// offered even when the record is gone.
func (rt *Router) unsavedRunView(svc store.DesiredService) *unsavedRun {
	run := rt.unsavedRunOf(svc.Name)
	held := store.HeldForKeepFiles(svc)
	switch {
	case run != nil && run.State == unsavedRunning:
		return run
	case !held && run != nil && run.State == unsavedStuck:
		return nil
	case !held || (run != nil && run.State == unsavedStuck):
		return run
	}
	return &unsavedRun{State: unsavedStuck, Step: "undo", Message: keepStuckText, Folders: heldRunFolders(svc)}
}

func (rt *Router) stuckText(ctx context.Context, svc store.DesiredService) string {
	h, err := rt.heldKeepOf(svc)
	if err != nil {
		return keepStuckText
	}
	return h.stuckText(ctx)
}

func (rt *Router) finishStuckRun(app, msg string, stop *keepNeedsPerson) {
	rt.setUnsavedRun(app, func(run *unsavedRun) { run.giveUp = stop != nil && stop.giveUp })
	rt.finishUnsavedRun(app, unsavedStuck, msg)
}

func (rt *Router) holdMAC(svc store.DesiredService) string {
	return rt.keepMAC("keep-files-give-up", []byte(svc.Name+"\x00"+svc.MaintenanceHold))
}

// giveUpHash is only given out once an attempt found that nothing else can end the hold.
func (rt *Router) giveUpHash(svc store.DesiredService) string {
	run := rt.unsavedRunOf(svc.Name)
	if !store.HeldForKeepFiles(svc) || run == nil || run.State != unsavedStuck || !run.giveUp {
		return ""
	}
	return rt.holdMAC(svc)
}

func writeKeepBusy(w http.ResponseWriter) {
	writeCodedError(w, http.StatusConflict, "busy", "files are being copied for this app already, wait for it to finish")
}

// giveUpKeep starts a held app without its files. It deletes no volume.
func (rt *Router) giveUpKeep(w http.ResponseWriter, r *http.Request, svc store.DesiredService, hash string) {
	if !store.HeldForKeepFiles(svc) {
		writeCodedError(w, http.StatusConflict, "not_held", "no unfinished copy holds this app stopped")
		return
	}
	shown := rt.giveUpHash(svc)
	if shown == "" || !hmac.Equal([]byte(shown), []byte(hash)) {
		writeCodedError(w, http.StatusConflict, "plan_changed", "the state of this copy changed: look at it again, and try to finish it before you give the files up")
		return
	}
	run, started, err := rt.startUnsavedRun(svc.Name, heldRunFolders(svc))
	if err != nil || !started {
		writeKeepBusy(w)
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), keepRollbackTimeout)
	defer cancel()
	state, msg, err := rt.releaseWithoutFiles(ctx, svc)
	if err != nil {
		rt.logger.Warn("api: keep files: give up failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
		var stop *keepNeedsPerson
		if errors.As(err, &stop) {
			rt.finishStuckRun(svc.Name, stop.msg, nil)
			writeCodedError(w, http.StatusConflict, "not_needed", stop.msg)
			return
		}
		rt.finishStuckRun(svc.Name, rt.stuckText(ctx, svc), nil)
		writeCodedError(w, http.StatusServiceUnavailable, "state_unknown", "could not check the old container, try again")
		return
	}
	hold, _ := store.ParseKeepFilesHold(svc)
	rt.forgetUnsaved(svc.Name)
	rt.finishUnsavedRun(svc.Name, state, msg)
	by := keepCaller{actor: rt.accessActor(r), req: r}
	rt.auditKeep(by, svc.Name, hold.Volumes, http.StatusOK, state)
	rt.keepEvent(ctx, by, svc.Name, "Ended an unfinished file copy", msg)
	if done := rt.unsavedRunOf(svc.Name); done != nil {
		run = *done
	}
	writeJSON(w, http.StatusOK, keepStartedResource{Run: run})
}

// releaseWithoutFiles looks once more, so that files which can still be saved are never given up.
func (rt *Router) releaseWithoutFiles(ctx context.Context, svc store.DesiredService) (state, msg string, err error) {
	defer lockAppName(svc.Name)()
	h, err := rt.heldKeepOf(svc)
	var unreadable *keepNeedsPerson
	if errors.As(err, &unreadable) {
		holder, ok := rt.apps.(mailHolder)
		if !ok {
			return "", "", errors.New("container access is not configured")
		}
		h = &heldKeep{rt: rt, holder: holder, app: svc.Name, value: svc.MaintenanceHold}
		return unsavedGivenUp, "The app was started without the files of its old container.", h.release(ctx)
	}
	if err != nil {
		return "", "", err
	}
	return h.giveUp(ctx)
}

func (rt *Router) keepEvent(ctx context.Context, by keepCaller, app, title, detail string) {
	e := store.AppEvent{AppName: app, Kind: store.AppEventConfigChange, Title: title, Detail: detail}
	if by.req != nil {
		rt.recordAppEvent(by.req.WithContext(ctx), e)
		return
	}
	s := rt.appEvents()
	if s == nil {
		return
	}
	e.Actor = "system"
	if err := s.AddAppEvent(ctx, e); err != nil {
		rt.logger.Warn("api: keep files: record event failed", slog.String("name", app), slog.String("error", err.Error()))
	}
}

// retryHeldKeep finishes a run that left the app stopped.
func (rt *Router) retryHeldKeep(w http.ResponseWriter, r *http.Request, svc store.DesiredService) {
	run, started, err := rt.startUnsavedRun(svc.Name, heldRunFolders(svc))
	if err != nil || !started {
		writeKeepBusy(w)
		return
	}
	ctx := context.WithoutCancel(r.Context())
	by := keepCaller{actor: rt.accessActor(r), req: r.Clone(ctx)}
	go func() {
		if rt.settleKeepHold(ctx, svc, by) != keepNextNone {
			rt.recoverKeepHold(ctx, svc.Name, keepRecoverFirstWait)
		}
	}()
	writeJSON(w, http.StatusAccepted, keepStartedResource{Run: run})
}

// RecoverKeepFilesHolds finishes, in the background, every keep run that a restart of the control plane cut off.
// It asks again until the engine answers, because a held app is down.
func (rt *Router) RecoverKeepFilesHolds(ctx context.Context) {
	ctx = context.WithoutCancel(ctx)
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		rt.logger.Warn("api: keep files recovery: list apps failed", slog.String("error", err.Error()))
		time.AfterFunc(keepRecoverWaitMax, func() { rt.RecoverKeepFilesHolds(ctx) })
		return
	}
	for _, svc := range svcs {
		if store.HeldForKeepFiles(svc) {
			go rt.recoverKeepHold(ctx, svc.Name, 0)
		}
	}
}

type keepNext int

const (
	keepNextNone keepNext = iota
	keepNextRetry
	// keepNextStart: the next attempt waits until the app is started.
	keepNextStart
)

// recoverKeepHold tries on until the hold ends or only a person can end it. One loop per app is enough, so one that
// starts after a failed attempt (first above zero) leaves the work to a loop that is there already.
func (rt *Router) recoverKeepHold(ctx context.Context, app string, first time.Duration) {
	rt.unsaved.mu.Lock()
	if first > 0 && rt.unsaved.recovering[app] {
		rt.unsaved.mu.Unlock()
		return
	}
	if rt.unsaved.recovering == nil {
		rt.unsaved.recovering = map[string]bool{}
	}
	rt.unsaved.recovering[app] = true
	rt.unsaved.mu.Unlock()
	defer func() {
		rt.unsaved.mu.Lock()
		defer rt.unsaved.mu.Unlock()
		delete(rt.unsaved.recovering, app)
	}()
	system := keepCaller{actor: accessActor{kind: "system", id: "keep-files", name: "file copy recovery"}}
	time.Sleep(first)
	next := keepNextRetry
	for wait := keepRecoverFirstWait; ; {
		svc, err := rt.apps.GetDesiredService(ctx, app)
		switch {
		case errors.Is(err, store.ErrServiceNotFound), err == nil && !store.HeldForKeepFiles(*svc):
			return
		case err == nil && next == keepNextStart && svc.Suspended:
			// Only the app row is read here, so asking often costs little and a start is noticed soon.
			time.Sleep(keepRecoverFirstWait)
			continue
		case err == nil:
			// A person may be trying at the same time. Their attempt counts too.
			if _, started, serr := rt.startUnsavedRun(app, heldRunFolders(*svc)); serr == nil && started {
				if next = rt.settleKeepHold(ctx, *svc, system); next == keepNextNone {
					return
				}
			}
		}
		if next == keepNextStart {
			wait = keepRecoverFirstWait
		}
		time.Sleep(wait)
		wait = min(wait*2, keepRecoverWaitMax)
	}
}

// settleKeepHold makes one attempt and records it. next says when a later attempt can end differently.
func (rt *Router) settleKeepHold(ctx context.Context, svc store.DesiredService, by keepCaller) (next keepNext) {
	ctx, cancel := context.WithTimeout(ctx, keepRollbackTimeout)
	defer cancel()
	defer rt.forgetUnsaved(svc.Name)
	hold, _ := store.ParseKeepFilesHold(svc)
	kept, err := rt.trySettle(ctx, svc)
	left := &heldKeep{rt: rt, app: svc.Name, hold: hold}
	volumes := left.volumeText()
	var stop *keepNeedsPerson
	if err != nil {
		rt.logger.Error("api: keep files: app stays held", slog.String("name", svc.Name), slog.String("error", err.Error()))
		next = keepNextAfter(err)
		var msg string
		switch {
		case errors.As(err, &stop):
			msg = stop.msg
		case kept:
			msg = "The files are safe on volume " + volumes + ", but the app could not be started with them yet. Try again to finish it."
		default:
			msg = rt.stuckText(ctx, svc)
		}
		// The background asks again and again, so only its last word is recorded.
		if next == keepNextNone || by.req != nil {
			rt.auditKeep(by, svc.Name, hold.Volumes, http.StatusInternalServerError, "stopped")
		}
		rt.finishStuckRun(svc.Name, msg, stop)
		return next
	}
	if kept {
		msg := "An interrupted copy was finished, the files are on volume " + volumes + "."
		rt.auditKeep(by, svc.Name, hold.Volumes, http.StatusOK, "kept")
		rt.keepEvent(ctx, by, svc.Name, "Kept files in a volume", msg)
		rt.finishUnsavedRun(svc.Name, unsavedDone, msg)
		return keepNextNone
	}
	// Nothing proves after a restart who made a volume, so none is deleted here.
	msg := "An interrupted copy was undone, the app runs as before. " + left.copyText(ctx)
	rt.auditKeep(by, svc.Name, hold.Volumes, http.StatusConflict, "undone")
	rt.keepEvent(ctx, by, svc.Name, "File copy undone", msg)
	rt.finishUnsavedRun(svc.Name, unsavedFailed, msg)
	return keepNextNone
}

func keepNextAfter(err error) keepNext {
	var stop *keepNeedsPerson
	switch {
	case !errors.As(err, &stop) || stop.again:
		return keepNextRetry
	case stop.suspended:
		return keepNextStart
	}
	return keepNextNone
}

func (rt *Router) trySettle(ctx context.Context, svc store.DesiredService) (bool, error) {
	defer lockAppName(svc.Name)()
	h, err := rt.heldKeepOf(svc)
	if err != nil {
		return false, err
	}
	return h.settle(ctx)
}
