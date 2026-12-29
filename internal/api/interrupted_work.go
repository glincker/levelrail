package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// What is known about the files of a cut off move or restore.
const (
	// interruptedSourceComplete and interruptedTargetComplete are about a move: where the whole files are.
	interruptedSourceComplete = "source_complete"
	interruptedTargetComplete = "target_complete"
	interruptedPlacedAnew     = "placed_anew"
	// The rest is about a volume restore.
	interruptedToCheck        = "to_check"
	interruptedCopyComplete   = "copy_complete"
	interruptedUntouched      = "untouched"
	interruptedRestoredLater  = "restored_later"
	interruptedCopyUnverified = "copy_unverified"
	interruptedNoCopy         = "no_copy"
	interruptedVolumeGone     = "volume_gone"
	interruptedNotChecked     = "not_checked"

	interruptedStart   = "start"
	interruptedFinish  = "finish"
	interruptedPutBack = "put_back"
	interruptedAgain   = "again"

	// moveStepWasStopped is on a move whose app was stopped by hand before it.
	moveStepWasStopped = "was_stopped"
	// moveStepPlacement comes after every volume was copied.
	moveStepPlacement = "update_placement"

	interruptedLookTimeout = time.Minute
	// interruptedLookKeep is how long a page may show the same look at the safety copies. A decision never uses it.
	interruptedLookKeep = 15 * time.Second
)

type interruptedWorkStore interface {
	ListInterruptedWork(ctx context.Context, app string) ([]store.InterruptedWork, error)
	ClaimInterruptedRestore(ctx context.Context, id string) error
	ReleaseInterruptedRestore(ctx context.Context, id string, now time.Time) error
	FinishRestoreHistory(ctx context.Context, id, status, errMsg, finishedAt string) error
	EndInterruptedMoves(ctx context.Context, app, note string) error
	EndInterruptedRestores(ctx context.Context, app, volume, note string) error
	VolumeWorkRunning(ctx context.Context, app string) (bool, error)
	VolumeWorkStartHold(ctx context.Context, app string) (string, error)
	ListUnfinishedVolumeRestores(ctx context.Context) ([]store.UnfinishedVolumeRestore, error)
	ListServiceVolumeRestoreHistory(ctx context.Context, serviceName, volumeName string) ([]store.RestoreHistory, error)
}

func (rt *Router) interruptedStore() (interruptedWorkStore, bool) {
	// ref: 07130856bc0d
	st, ok := rt.apps.(interruptedWorkStore)
	return st, ok
}

type interruptedAction struct {
	Action string `json:"action"`
	Text   string `json:"text"`
	// Risk is set when the app may miss files afterwards.
	Risk string `json:"risk,omitempty"`
}

// interruptedItem is one cut off move or volume restore whose app is still stopped.
type interruptedItem struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	App  string `json:"app"`
	// Volume is the restored volume, empty for a move.
	Volume string `json:"volume,omitempty"`
	// Step is the last step a move reached.
	Step     string `json:"step,omitempty"`
	FromNode string `json:"from_node,omitempty"`
	ToNode   string `json:"to_node,omitempty"`
	State    string `json:"state"`
	Summary  string `json:"summary"`
	// WasStopped is true when it is known that the app was stopped by hand before.
	WasStopped bool   `json:"was_stopped"`
	BackupID   string `json:"backup_id,omitempty"`
	// CopyVolume holds the files from before the restore. OtherCopies cannot be proven complete.
	CopyVolume  string              `json:"copy_volume,omitempty"`
	CopyTakenAt string              `json:"copy_taken_at,omitempty"`
	OtherCopies []string            `json:"other_copies,omitempty"`
	StartedAt   string              `json:"started_at"`
	NoticedAt   string              `json:"noticed_at"`
	Actions     []interruptedAction `json:"actions"`
	// PlanHash confirms exactly what is shown here. It is only given for one app.
	PlanHash string `json:"plan_hash,omitempty"`

	work   store.InterruptedWork
	use    backup.SafetyCopy
	copies []backup.SafetyCopy
	docker string
}

type interruptedListResource struct {
	Items []interruptedItem `json:"items"`
}

type interruptedAppResource struct {
	App   string            `json:"app"`
	Items []interruptedItem `json:"items"`
	// Busy is true while a move or restore of the app runs, so nothing can be decided now.
	Busy bool            `json:"busy"`
	Run  *interruptedRun `json:"run,omitempty"`
}

// handleListInterruptedWork lists the app moves and volume restores that a control plane restart cut off and whose app is still stopped.
// It reads only the control plane's own records. The files of a restore are looked at when one app is opened.
//
// Route: GET /api/v1/recovery/interrupted.
func (rt *Router) handleListInterruptedWork(w http.ResponseWriter, r *http.Request) {
	out := interruptedListResource{Items: []interruptedItem{}}
	st, ok := rt.interruptedStore()
	if !ok {
		writeJSON(w, http.StatusOK, out)
		return
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: interrupted work: resolve access", err)
		return
	}
	works, err := st.ListInterruptedWork(r.Context(), "")
	if err != nil {
		rt.internalError(w, "api: interrupted work: list", err)
		return
	}
	var apps map[string]store.DesiredService
	for _, work := range works {
		if !canSee(work.App) {
			continue
		}
		if apps == nil {
			list, err := rt.apps.ListDesiredServices(r.Context())
			if err != nil {
				rt.internalError(w, "api: interrupted work: load apps", err)
				return
			}
			apps = make(map[string]store.DesiredService, len(list))
			for _, s := range list {
				apps[s.Name] = s
			}
		}
		svc, ok := apps[work.App]
		if !ok {
			// The list leaves out CI services, so a miss is confirmed by name.
			one, err := rt.apps.GetDesiredService(r.Context(), work.App)
			if errors.Is(err, store.ErrServiceNotFound) {
				continue
			}
			if err != nil {
				rt.internalError(w, "api: interrupted work: load app", err)
				return
			}
			svc = *one
		}
		item := rt.interruptedItemOf(r.Context(), svc, work)
		item.Actions = []interruptedAction{}
		out.Items = append(out.Items, item)
	}
	writeJSON(w, http.StatusOK, out)
}

// handleGetInterruptedWork shows what a control plane restart cut off for one app, where its complete files are, and what can be done.
// It changes nothing. For a restore it reads the notes beside the safety copies on the app's server.
//
// Route: GET /api/v1/apps/{name}/interrupted-work.
func (rt *Router) handleGetInterruptedWork(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: interrupted work: load app", err, slog.String("name", name))
		return
	}
	out := interruptedAppResource{App: name, Items: []interruptedItem{}, Run: rt.interruptedRunOf(name)}
	st, ok := rt.interruptedStore()
	if !ok {
		writeJSON(w, http.StatusOK, out)
		return
	}
	if out.Busy, err = st.VolumeWorkRunning(r.Context(), name); err != nil {
		rt.internalError(w, "api: interrupted work: look for running work", err, slog.String("name", name))
		return
	}
	out.Busy = out.Busy || (out.Run != nil && out.Run.State == interruptedRunRunning)
	if !out.Busy {
		if out.Items, err = rt.interruptedItems(r.Context(), *svc, false); err != nil {
			rt.internalError(w, "api: interrupted work: read", err, slog.String("name", name))
			return
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// interruptedItems is everything that waits for svc, looked at in full and with its hash. fresh looks at the safety
// copies now, a decision needs that; otherwise an answer from moments ago will do.
func (rt *Router) interruptedItems(ctx context.Context, svc store.DesiredService, fresh bool) ([]interruptedItem, error) {
	out := []interruptedItem{}
	st, ok := rt.interruptedStore()
	if !ok || !svc.Suspended {
		return out, nil
	}
	works, err := st.ListInterruptedWork(ctx, svc.Name)
	if err != nil {
		return nil, err
	}
	for _, work := range works {
		item := rt.interruptedItemOf(ctx, svc, work)
		if item.State == interruptedToCheck {
			if err := rt.lookAtRestore(ctx, svc, st, &item, fresh); err != nil {
				return nil, err
			}
		}
		out = append(out, item)
	}
	restoreWaits := slices.ContainsFunc(out, func(it interruptedItem) bool {
		return it.Kind == store.InterruptedVolumeRestore && it.State != interruptedRestoredLater
	})
	for i := range out {
		out[i].Summary = interruptedSummary(out[i])
		out[i].Actions = rt.interruptedActions(ctx, out[i], len(out) > 1)
		if restoreWaits {
			// A move would copy the half filled volume.
			out[i].Actions = slices.DeleteFunc(out[i].Actions, func(a interruptedAction) bool { return a.Action == interruptedFinish })
		}
		if out[i].PlanHash, err = rt.interruptedHash(svc, out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// interruptedNodeName is "" for a caller who may not list the servers.
func (rt *Router) interruptedNodeName(ctx context.Context, node string) string {
	if scope, ok := callerTeamScope(ctx); ok && scope != nil && !scope.instance {
		return ""
	}
	if name := rt.volumeNodeName(ctx, rt.volumeNode(node)); name != "" {
		return name
	}
	return "the control plane server"
}

// interruptedItemOf is what the control plane's own records say.
func (rt *Router) interruptedItemOf(ctx context.Context, svc store.DesiredService, work store.InterruptedWork) interruptedItem {
	item := interruptedItem{
		ID: work.ID, Kind: work.Kind, App: work.App, Volume: work.VolumeName, BackupID: work.BackupID,
		StartedAt: work.StartedAt, NoticedAt: work.SettledAt, work: work,
	}
	if work.Kind == store.InterruptedMove {
		item.FromNode, item.ToNode = rt.interruptedNodeName(ctx, work.FromNodeID), rt.interruptedNodeName(ctx, work.ToNodeID)
		for _, s := range work.Steps {
			if s.Name == moveStepWasStopped {
				item.WasStopped = true
				continue
			}
			item.Step = s.Name
		}
		// The placement decides whether the last step took effect. Without that step somebody placed the app by hand,
		// which copies nothing.
		placing := slices.ContainsFunc(work.Steps, func(s store.AppVolumeMoveStep) bool { return s.Name == moveStepPlacement })
		node := rt.volumeNode(svc.NodeID)
		switch {
		case placing && node == rt.volumeNode(work.ToNodeID):
			item.State = interruptedTargetComplete
		case node == rt.volumeNode(work.FromNodeID):
			item.State = interruptedSourceComplete
		default:
			item.State = interruptedPlacedAnew
		}
	} else {
		item.State = interruptedToCheck
		item.FromNode = rt.interruptedNodeName(ctx, svc.NodeID)
		if work.LaterRestoreID != "" {
			item.State = interruptedRestoredLater
		}
	}
	item.Summary = interruptedSummary(item)
	return item
}

// lookAtRestore finds out what the restore did to the volume. Only marks written by the restore itself count, so a
// server that does not answer or a copy without a mark never reads as safe.
func (rt *Router) lookAtRestore(ctx context.Context, svc store.DesiredService, st interruptedWorkStore, item *interruptedItem, fresh bool) error {
	volume, ok := store.ServiceVolumeDockerName(svc, item.Volume)
	if !ok {
		item.State = interruptedVolumeGone
		return nil
	}
	item.docker = volume
	history, err := st.ListServiceVolumeRestoreHistory(ctx, svc.Name, item.Volume)
	if err != nil {
		return err
	}
	slices.Reverse(history)
	at := slices.IndexFunc(history, func(h store.RestoreHistory) bool { return h.ID == item.ID })
	if at < 0 {
		return fmt.Errorf("restore %q is not in the history of its volume", item.ID)
	}
	if state, _ := restoreFacts(history[at:], nil); state == interruptedUntouched {
		// The records alone prove it, also when the server does not answer.
		item.State = state
		return nil
	}
	item.State = interruptedNotChecked
	if rt.execRuntime == nil || rt.offlineOrUnknown(ctx, svc) {
		return nil
	}
	if item.copies, err = rt.safetyCopies(ctx, svc, volume, fresh); err != nil {
		rt.logger.Warn("api: interrupted work: safety copies not checked", slog.String("name", svc.Name), slog.String("error", err.Error()))
		return nil
	}
	item.State, item.use = restoreFacts(history[at:], item.copies)
	if item.State == interruptedCopyComplete {
		item.CopyVolume, item.CopyTakenAt = item.use.Volume, item.use.TakenAt
	}
	for _, c := range item.copies {
		if !c.Started {
			item.OtherCopies = append(item.OtherCopies, c.Volume)
		}
	}
	return nil
}

type safetyLookKey struct {
	rt                *Router
	app, node, volume string
}

type safetyLook struct {
	copies []backup.SafetyCopy
	at     time.Time
}

// safetyLooks spares the server a helper container for every poll of an open page.
var safetyLooks = struct {
	mu    sync.Mutex
	m     map[safetyLookKey]safetyLook
	group singleflight.Group
}{m: map[safetyLookKey]safetyLook{}}

func (rt *Router) safetyCopies(ctx context.Context, svc store.DesiredService, volume string, fresh bool) ([]backup.SafetyCopy, error) {
	key := safetyLookKey{rt, svc.Name, svc.NodeID, volume}
	look := func() ([]backup.SafetyCopy, error) {
		// Shared by everybody who waits, so one closed page must not end it.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), interruptedLookTimeout)
		defer cancel()
		runtime, err := rt.execRuntime(svc.NodeID)
		if err != nil {
			return nil, err
		}
		volumes, err := rt.listVolumesOn(ctx, rt.volumeNode(svc.NodeID))
		if err != nil {
			return nil, err
		}
		copies, err := backup.FindSafetyCopies(ctx, runtime, volume, volumeNames(volumes))
		if err != nil {
			return nil, err
		}
		safetyLooks.mu.Lock()
		defer safetyLooks.mu.Unlock()
		safetyLooks.m[key] = safetyLook{copies: copies, at: time.Now()}
		return copies, nil
	}
	if fresh {
		return look()
	}
	safetyLooks.mu.Lock()
	last, ok := safetyLooks.m[key]
	safetyLooks.mu.Unlock()
	if ok && time.Since(last.at) < interruptedLookKeep {
		return last.copies, nil
	}
	v, err, _ := safetyLooks.group.Do(fmt.Sprintf("%p\x00%s\x00%s\x00%s", rt, svc.Name, svc.NodeID, volume), func() (any, error) { return look() })
	copies, _ := v.([]backup.SafetyCopy)
	return copies, err
}

func (rt *Router) dropSafetyLooks(app string) {
	safetyLooks.mu.Lock()
	defer safetyLooks.mu.Unlock()
	maps.DeleteFunc(safetyLooks.m, func(k safetyLookKey, _ safetyLook) bool { return k.rt == rt && k.app == app })
}

func volumeNames(volumes []docker.NamedVolume) []string {
	out := make([]string, 0, len(volumes))
	for _, v := range volumes {
		out = append(out, v.Name)
	}
	// The order ends up in the plan hash.
	slices.Sort(out)
	return out
}

// restoreFacts goes through the cut off restore and the ones after it, oldest first. The first of them that finished
// its copy still saw the files from before; a later copy can hold half restored ones. A run counts as harmless only
// when its record or its copy proves it.
func restoreFacts(runs []store.RestoreHistory, copies []backup.SafetyCopy) (string, backup.SafetyCopy) {
	for _, run := range runs {
		switch {
		case run.Error == store.VolumeRestoreCutOffEarlyMessage:
			continue
		case run.Status == store.BackupStatusSucceeded:
			// It replaced one database file only, a full one would have ended the item.
			continue
		case run.Status == store.BackupStatusFailed && backup.LeftVolumeAsBefore(run.Error):
			continue
		}
		i := slices.IndexFunc(copies, func(c backup.SafetyCopy) bool { return c.Run == run.ID && c.Started })
		switch {
		case i >= 0 && copies[i].Complete:
			return interruptedCopyComplete, copies[i]
		case i >= 0:
			// It ended while the files were copied aside, so it had not changed the volume yet.
		case slices.ContainsFunc(copies, func(c backup.SafetyCopy) bool { return !c.Started }):
			return interruptedCopyUnverified, backup.SafetyCopy{}
		default:
			return interruptedNoCopy, backup.SafetyCopy{}
		}
	}
	return interruptedUntouched, backup.SafetyCopy{}
}

func interruptedStepText(step string) string {
	if volume, ok := strings.CutPrefix(step, appMoveVolumeStep); ok {
		return "while it copied the volume " + volume
	}
	switch step {
	case "stop_app":
		return "while the app was being stopped"
	case "update_placement", "resume_app":
		return "after every volume was copied"
	}
	return "before it was done"
}

func nodeOr(name, other string) string {
	if name == "" {
		return other
	}
	return name
}

func interruptedSummary(it interruptedItem) string {
	var text string
	from, to := nodeOr(it.FromNode, "its server"), nodeOr(it.ToNode, "another server")
	if it.Kind == store.InterruptedMove {
		from = nodeOr(it.FromNode, "the old server")
		text = fmt.Sprintf("A restart cut off the move of %s to %s %s. %s is stopped. ", it.App, to, interruptedStepText(it.Step), it.App)
		switch it.State {
		case interruptedSourceComplete:
			text += "Its files on " + from + " are complete."
		case interruptedTargetComplete:
			text += "Its files on " + nodeOr(it.ToNode, "the new server") + " are complete, and it is already placed there."
		default:
			text += "It was placed on another server since, so check there which files it has before you start it."
		}
		if it.WasStopped {
			text += " It was already stopped before the move."
		}
		return text
	}
	text = fmt.Sprintf("A restart cut off the restore of volume %s of %s. %s is stopped. ", it.Volume, it.App, it.App)
	switch it.State {
	case interruptedCopyComplete:
		text += "The volume may be half filled. The files from before the restore are complete on " + it.CopyVolume + "."
	case interruptedUntouched:
		text += "It was cut off before it changed anything, so the files are as they were before."
	case interruptedRestoredLater:
		text += "A later restore of this volume succeeded, so the files are complete."
	case interruptedCopyUnverified:
		text += "The volume may be half filled. A copy of the earlier files may be on " + strings.Join(it.OtherCopies, ", ") + ", but nothing proves that it is complete, so look at it by hand."
	case interruptedNoCopy:
		text += "The volume may be half filled and no copy of the earlier files was found. Either it was empty, or safety copies are turned off."
	case interruptedVolumeGone:
		text += "The volume is no longer part of the app."
	case interruptedNotChecked:
		text += "Its files could not be looked at because " + from + " did not answer. That does not mean that files are missing."
	default:
		text += "Open it to see where the earlier files are."
	}
	return text
}

const interruptedRiskHalf = "the volume may hold only a part of its files"

func (rt *Router) interruptedActions(ctx context.Context, it interruptedItem, others bool) []interruptedAction {
	start := interruptedAction{Action: interruptedStart, Text: "Start " + it.App + " on its volumes as they are"}
	putBack := interruptedAction{Action: interruptedPutBack, Text: "Put the previous files back on volume " + it.Volume + " and start " + it.App}
	out := []interruptedAction{}
	if others {
		start.Risk = "other cut off work of this app is still open and is closed by the start"
	}
	switch it.State {
	case interruptedSourceComplete:
		start.Text = "Start " + it.App + " on " + nodeOr(it.FromNode, "the old server")
		finish := interruptedAction{Action: interruptedFinish, Text: "Finish the move to " + nodeOr(it.ToNode, "the new server") + ": every volume is copied again from the start"}
		return append(out, start, finish)
	case interruptedTargetComplete:
		start.Text = "Start " + it.App + " on " + nodeOr(it.ToNode, "the new server")
		return append(out, start)
	case interruptedPlacedAnew:
		start.Risk = "it is not known whether its files are on the server it is placed on now"
		return append(out, start)
	case interruptedRestoredLater:
		return append(out, start)
	case interruptedNotChecked, interruptedToCheck:
		return out
	case interruptedVolumeGone:
		start.Risk = "the restored volume is no longer mounted"
		return append(out, start)
	case interruptedUntouched:
		out = append(out, start)
	case interruptedCopyComplete:
		out, start.Risk = append(out, putBack), interruptedRiskHalf
	default:
		start.Risk = interruptedRiskHalf
	}
	if rt.interruptedBackupUsable(ctx, it) {
		out = append(out, interruptedAction{Action: interruptedAgain, Text: "Run the restore of volume " + it.Volume + " again and start " + it.App})
	}
	if it.State != interruptedUntouched {
		out = append(out, start)
	}
	return out
}

func (rt *Router) interruptedBackupUsable(ctx context.Context, it interruptedItem) bool {
	if rt.serviceVolumeRestoreRunner == nil {
		return false
	}
	h, err := rt.backupHistory.GetBackupHistory(ctx, it.BackupID)
	return err == nil && h.Status == store.BackupStatusSucceeded && h.ServiceName == it.App && h.VolumeName == it.Volume
}

// interruptedHash binds a confirmation to what was shown, including the copy that would be used.
func (rt *Router) interruptedHash(svc store.DesiredService, it interruptedItem) (string, error) {
	raw, err := json.Marshal(struct {
		Item   interruptedItem
		Node   string
		Docker string
		Run    string
		Hold   string
	}{it, svc.NodeID, it.docker, it.use.Run, svc.MaintenanceHold})
	if err != nil {
		return "", fmt.Errorf("describe interrupted work: %w", err)
	}
	return rt.keepMAC("interrupted-work", raw), nil
}

// addUnfinishedRestores marks the safety copies of cut off and running restores as in use, so no cleanup offers them.
func (rt *Router) addUnfinishedRestores(ctx context.Context, busy map[string]bool) error {
	st, ok := rt.interruptedStore()
	if !ok {
		return nil
	}
	patterns, err := backup.UnfinishedRestorePatterns(ctx, st)
	if err != nil {
		return err
	}
	for _, p := range patterns {
		busy[p] = true
	}
	return nil
}

// unfinishedRestoreLock says why a safety copy must stay. Not knowing counts as locked.
func (rt *Router) unfinishedRestoreLock(name string) (bool, string) {
	if !strings.HasPrefix(name, "app-") || !strings.Contains(name, "-safety-") {
		return false, ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), heldVolumeLookupTimeout)
	defer cancel()
	busy := map[string]bool{}
	if err := rt.addUnfinishedRestores(ctx, busy); err != nil {
		return true, "it could not be checked whether a cut off restore still needs it, try again"
	}
	if store.VolumeListed(busy, name) {
		return true, "it holds the files from before a restore that was cut off, decide on the app's Storage page first"
	}
	return false, ""
}
