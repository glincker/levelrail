package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/unsaveddata"
)

// maxKeepFolders bounds one request, each folder becomes a volume.
const maxKeepFolders = 20

// keepBlock is why files cannot be kept now.
type keepBlock struct {
	Status  int
	Code    string
	Message string
}

func refuseKeep(status int, code, format string, a ...any) *keepBlock {
	// ref: cc725813098a
	return &keepBlock{Status: status, Code: code, Message: fmt.Sprintf(format, a...)}
}

func (b *keepBlock) write(w http.ResponseWriter) { writeCodedError(w, b.Status, b.Code, b.Message) }

type keepFolder struct {
	Path    string `json:"path"`
	Volume  string `json:"volume"`
	Reason  string `json:"reason"`
	Files   int    `json:"files"`
	Bytes   int64  `json:"bytes"`
	AtLeast bool   `json:"at_least"`
}

type keepVolume struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type keepNote struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type keepDeclare struct {
	File string `json:"file"`
	Text string `json:"text"`
}

// keepPlan is what a run will do, with the state it starts from.
type keepPlan struct {
	App       string `json:"app"`
	Image     string `json:"image"`
	Container string `json:"container"`
	// Folders become new volumes.
	Folders []keepFolder `json:"folders"`
	// VolumesNow are the app's volumes today. They are left as they are.
	VolumesNow []keepVolume `json:"volumes_now"`
	// Lost are folders found that this plan does not keep.
	Lost       []unsavedFolderResource `json:"lost"`
	OtherFiles int                     `json:"other_files"`
	Pending    int                     `json:"pending_changes"`
	// PendingKeys names the saved changes the restart makes live, never their values.
	PendingKeys []string      `json:"pending_keys"`
	NeedBytes   int64         `json:"need_bytes"`
	FreeBytes   int64         `json:"free_bytes"`
	Notes       []keepNote    `json:"notes"`
	Declare     []keepDeclare `json:"declare"`

	containerID string
	release     string
	nodeID      string
	volumes     []store.ServiceVolume
	// settings is a digest of every value the new container is created with.
	settings string
}

type keepPlanResource struct {
	Plan keepPlan `json:"plan"`
	Hash string   `json:"plan_hash"`
}

type keepRequestFolder struct {
	Path   string `json:"path"`
	Volume string `json:"volume,omitempty"`
}

type keepRequest struct {
	// Folders to keep. Empty keeps every folder found.
	Folders []keepRequestFolder `json:"folders,omitempty"`
	// LeaveOthers accepts that folders found but not listed are deleted by the restart.
	LeaveOthers bool `json:"leave_others,omitempty"`
	// GiveUp starts a held app without its files. PlanHash is then the give_up_hash that was shown.
	GiveUp   bool   `json:"give_up,omitempty"`
	PlanHash string `json:"plan_hash"`
}

// keepRefusal is every reason not to stop this app now. ownHold is the running job's hold, "" for a request.
// Protection comes first, so nothing is read or saved for an app that needs approval.
func (rt *Router) keepRefusal(ctx context.Context, svc store.DesiredService, ownHold string) *keepBlock {
	name := svc.Name
	lock, err := rt.appLock(ctx, name)
	if err != nil {
		rt.logger.Error("api: check app protection failed", slog.String("name", name), slog.String("error", err.Error()))
		return refuseKeep(http.StatusServiceUnavailable, "lock_unknown", "could not check whether the app is protected, retry later")
	}
	// This job's own hold reads as a lock for everything else. It is judged below.
	if lock != nil && !lock.Held {
		return refuseKeep(http.StatusLocked, "app_locked", "app is protected: %s; unprotect it first (CLI: apps unprotect %s)", lock.Reason, name)
	}
	env, protected, err := rt.protectedEnvironmentOf(ctx, name)
	if err != nil {
		rt.logger.Error("api: check protected environment failed", slog.String("name", name), slog.String("error", err.Error()))
		return refuseKeep(http.StatusServiceUnavailable, "environment_unknown", "could not check whether this app needs deploy approval, retry later")
	}
	if protected {
		return refuseKeep(http.StatusConflict, "protected_environment", "%s%s", approvalStateText(env), hintRuntimeChangeProtected)
	}
	frozen, why, err := rt.freezeCheck(ctx, name)
	if err != nil {
		rt.logger.Error("api: check deploy freeze failed", slog.String("name", name), slog.String("error", err.Error()))
		return refuseKeep(http.StatusServiceUnavailable, "freeze_unknown", "could not check whether deploys are frozen, retry later")
	}
	if frozen {
		return refuseKeep(http.StatusLocked, "frozen", "deploys are frozen: %s", why)
	}
	if code, reason := rt.unsavedUnsupported(ctx, svc); code != "" {
		return refuseKeep(http.StatusNotImplemented, code, "%s", reason)
	}
	if svc.Replicas > 1 || len(svc.ReplicaNodes) > 0 || svc.Workload != "" {
		return refuseKeep(http.StatusConflict, "replicas", "this app runs several copies and each has its own files: scale it to one copy first, the files are never merged")
	}
	if code, detail, err := rt.downHold(ctx, name); err != nil {
		rt.logger.Error("api: keep files: check moves failed", slog.String("name", name), slog.String("error", err.Error()))
		return refuseKeep(http.StatusServiceUnavailable, "state_unknown", "could not check whether the app is being moved, retry later")
	} else if code != "" {
		return refuseKeep(http.StatusConflict, code, "%s", detail)
	}
	if svc.MaintenanceHold != ownHold {
		return refuseKeep(http.StatusConflict, "held", "another operation holds this app stopped, wait for it to finish")
	}
	if ownHold != "" {
		return nil
	}
	if svc.Suspended {
		return refuseKeep(http.StatusConflict, unsavedCodeNotRunning, "the app is stopped: start it first")
	}
	if backup.CheckNoImport(name) != nil {
		return refuseKeep(http.StatusConflict, "busy", "files are being copied for this app already, wait for it to finish")
	}
	return nil
}

func logicalVolumes(svc store.DesiredService) (now []keepVolume, taken map[string]bool) {
	now, taken = []keepVolume{}, map[string]bool{}
	for _, v := range svc.Volumes {
		logical := strings.TrimPrefix(v.Name, store.ServiceVolumeName(svc.Name, ""))
		taken[logical] = true
		now = append(now, keepVolume{Name: logical, Path: v.ContainerPath})
	}
	return now, taken
}

// keepVolumeExists asks the engine for the volume. Not knowing counts as an error: an existing volume is never written to.
func (rt *Router) keepVolumeExists(ctx context.Context, name string) (bool, error) {
	c, ok := rt.containers.(interface {
		VolumeExists(ctx context.Context, name string) (bool, error)
	})
	if !ok {
		return false, fmt.Errorf("volumes cannot be listed on this control plane")
	}
	return c.VolumeExists(ctx, name)
}

// planKeep reads the container again and works out one run. It changes nothing.
func (rt *Router) planKeep(ctx context.Context, svc store.DesiredService, req keepRequest) (keepPlan, *keepBlock) {
	if no := rt.keepRefusal(ctx, svc, ""); no != nil {
		return keepPlan{}, no
	}
	s, err := rt.unsavedScanOf(ctx, svc, true)
	if err != nil {
		return keepPlan{}, refuseKeep(http.StatusServiceUnavailable, unsavedCodeUnreadable, "the check did not finish, try again")
	}
	switch {
	case s.Status == unsavedNotChecked:
		return keepPlan{}, refuseKeep(http.StatusConflict, s.Code, "%s", s.Reason)
	case s.Owned != 1 || s.Container.Name != unsavedRelease(svc):
		return keepPlan{}, refuseKeep(http.StatusConflict, "rollout_running", "a new version is starting or an old container is still there: wait until one container is left, then try again")
	case len(s.Report.Folders) == 0:
		return keepPlan{}, refuseKeep(http.StatusConflict, "nothing_to_keep", "%s", unsavedSummary(svc.Name, s))
	}
	now, taken := logicalVolumes(svc)
	plan := keepPlan{
		App: svc.Name, Image: s.Container.Image, Container: shortContainerID(s.Container.ID), VolumesNow: now,
		Folders: []keepFolder{}, Notes: []keepNote{}, Declare: []keepDeclare{}, PendingKeys: []string{},
		containerID: s.Container.ID, release: s.Container.Name, nodeID: svc.NodeID,
	}
	kept, no := rt.pickKeepFolders(ctx, svc, s, req, taken)
	if no != nil {
		return keepPlan{}, no
	}
	plan.Folders = kept
	lost := []unsaveddata.Folder{}
	for _, f := range slices.Concat(s.Report.Folders, s.Report.Blocked) {
		if !slices.ContainsFunc(kept, func(k keepFolder) bool { return k.Path == f.Path }) {
			lost = append(lost, f)
		}
	}
	plan.Lost = unsavedFolders(lost)
	if len(lost) > 0 && !req.LeaveOthers {
		return keepPlan{}, refuseKeep(http.StatusConflict, "others_lost", "the restart also deletes %s: keep it too, or accept that it is lost (leave_others, CLI: --leave-others)", lost[0].Path)
	}
	paths := make([]string, 0, len(kept))
	for _, f := range kept {
		paths = append(paths, f.Path)
		plan.volumes = append(plan.volumes, store.ServiceVolume{Name: store.ServiceVolumeName(svc.Name, f.Volume), ContainerPath: f.Path})
	}
	plan.OtherFiles = s.Report.OtherOutside(paths)
	if no := rt.keepVolumeClash(ctx, svc, plan); no != nil {
		return keepPlan{}, no
	}
	if no := rt.measureKeep(ctx, &plan); no != nil {
		return keepPlan{}, no
	}
	if pending, err := rt.computePendingChanges(ctx, svc); err != nil {
		return keepPlan{}, refuseKeep(http.StatusServiceUnavailable, "pending_unknown", "could not read whether saved changes are waiting, retry later")
	} else if pending.Pending {
		plan.Pending = max(len(pending.Changes), 1)
		for _, c := range pending.Changes {
			plan.PendingKeys = append(plan.PendingKeys, strings.TrimSpace(c.Kind+" "+strings.Join(c.Keys, ", ")))
		}
	}
	if plan.settings, err = rt.keepSettingsMark(ctx, svc); err != nil {
		return keepPlan{}, refuseKeep(http.StatusServiceUnavailable, "pending_unknown", "could not read the app's settings, retry later")
	}
	if no := rt.explainKeep(ctx, svc, s, &plan); no != nil {
		return keepPlan{}, no
	}
	return plan, nil
}

func (rt *Router) pickKeepFolders(ctx context.Context, svc store.DesiredService, s unsavedScan, req keepRequest, taken map[string]bool) ([]keepFolder, *keepBlock) {
	want := req.Folders
	if len(want) == 0 {
		for _, f := range s.Report.Folders {
			want = append(want, keepRequestFolder{Path: f.Path})
		}
	}
	if len(want) > maxKeepFolders {
		return nil, refuseKeep(http.StatusBadRequest, "too_many_folders", "at most %d folders can be kept at once", maxKeepFolders)
	}
	out := make([]keepFolder, 0, len(want))
	for _, q := range want {
		if slices.ContainsFunc(out, func(k keepFolder) bool { return k.Path == q.Path }) {
			return nil, refuseKeep(http.StatusBadRequest, "duplicate_folder", "folder %q is listed twice", q.Path)
		}
		i := slices.IndexFunc(s.Report.Folders, func(f unsaveddata.Folder) bool { return f.Path == q.Path })
		if i < 0 {
			if j := slices.IndexFunc(s.Report.Blocked, func(f unsaveddata.Folder) bool { return f.Path == q.Path }); j >= 0 {
				return nil, refuseKeep(http.StatusConflict, "folder_blocked", "no volume can go over %s: %s", q.Path, unsavedBlockedText(s.Report.Blocked[j].Blocked))
			}
			return nil, refuseKeep(http.StatusConflict, "folder_not_found", "%q is not one of the folders found in this app", q.Path)
		}
		f := s.Report.Folders[i]
		k := keepFolder{Path: f.Path, Volume: q.Volume, Reason: f.Reason, Files: f.Files, Bytes: f.Bytes, AtLeast: f.AtLeast}
		if no := rt.nameKeepVolume(ctx, svc, &k, taken); no != nil {
			return nil, no
		}
		taken[k.Volume] = true
		out = append(out, k)
	}
	return out, nil
}

// nameKeepVolume checks a chosen name or suggests a free one. A volume that exists is never used.
func (rt *Router) nameKeepVolume(ctx context.Context, svc store.DesiredService, k *keepFolder, taken map[string]bool) *keepBlock {
	chosen := k.Volume != ""
	if chosen && !volumeNameRe.MatchString(k.Volume) {
		return refuseKeep(http.StatusBadRequest, "volume_name", "volume name %q must be lowercase letters, numbers and hyphens, starting with a letter", k.Volume)
	}
	for range maxKeepFolders {
		if !chosen {
			k.Volume = unsaveddata.VolumeName(k.Path, taken)
		} else if taken[k.Volume] {
			return refuseKeep(http.StatusConflict, "volume_exists", "this app already has a volume named %q: choose another name", k.Volume)
		}
		exists, err := rt.keepVolumeExists(ctx, store.ServiceVolumeName(svc.Name, k.Volume))
		if err != nil {
			rt.logger.Warn("api: keep files: volume check failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
			return refuseKeep(http.StatusBadGateway, "volume_unknown", "could not check whether the volume name is free, try again")
		}
		if !exists {
			return nil
		}
		if chosen {
			break
		}
		taken[k.Volume] = true
	}
	return refuseKeep(http.StatusConflict, "volume_exists", "a volume named %q is already on this server and may hold data: choose another name", k.Volume)
}

func (rt *Router) keepVolumeClash(ctx context.Context, svc store.DesiredService, plan keepPlan) *keepBlock {
	unknown := func(err error) *keepBlock {
		rt.logger.Error("api: keep files: volume clash check failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
		return refuseKeep(http.StatusServiceUnavailable, "state_unknown", "could not check the app's volumes, retry later")
	}
	if msg, err := rt.volumeCollision(ctx, svc.Name, plan.volumes); err != nil {
		return unknown(err)
	} else if msg != "" {
		return refuseKeep(http.StatusConflict, "volume_exists", "%s", msg)
	}
	if clash, err := rt.shareClashesVolume(ctx, svc.Name, plan.volumes); err != nil {
		return unknown(err)
	} else if clash != "" {
		return refuseKeep(http.StatusConflict, "already_mounted", "%s is already used by a network share", clash)
	}
	// A mount saved but not live yet is not in the container, so it is checked on its own.
	for _, v := range plan.volumes {
		if keepPathMounted(svc, v) {
			return refuseKeep(http.StatusConflict, "already_mounted", "a mount saved for this app covers %s or lies inside it: remove that mount, or restart the app to use it after copying the files yourself", v.ContainerPath)
		}
	}
	return nil
}

// keepPathMounted reports whether another mount of svc covers v's path or lies inside it.
func keepPathMounted(svc store.DesiredService, v store.ServiceVolume) bool {
	meets := func(p string) bool {
		return unsaveddata.Under(p, v.ContainerPath) || unsaveddata.Under(v.ContainerPath, p)
	}
	return slices.ContainsFunc(svc.Volumes, func(m store.ServiceVolume) bool { return m.Name != v.Name && meets(m.ContainerPath) }) ||
		slices.ContainsFunc(svc.BindMounts, func(m store.ServiceBindMount) bool { return meets(m.ContainerPath) })
}

// measureKeep reads every folder once, image files included, because the whole folder is copied.
func (rt *Router) measureKeep(ctx context.Context, plan *keepPlan) *keepBlock {
	set := rt.unsavedSettings()
	mctx, cancel := context.WithTimeout(ctx, time.Duration(set.Limit(ctx, runtimesettings.KeyUnsavedPlanMaxSecond))*time.Second)
	defer cancel()
	archive, ok := rt.containers.(docker.ArchiveRuntime)
	if !ok {
		return refuseKeep(http.StatusNotImplemented, unsavedCodeUnsupported, "container files cannot be read on this control plane")
	}
	var total int64
	for i := range plan.Folders {
		f := &plan.Folders[i]
		list, err := listContainerFolder(mctx, archive, plan.containerID, f.Path, 0)
		if err != nil && mctx.Err() == nil {
			rt.logger.Warn("api: keep files: measure failed", slog.String("name", plan.App), slog.String("error", err.Error()))
			return refuseKeep(http.StatusBadGateway, unsavedCodeUnreadable, "could not read %s in the container, try again", f.Path)
		}
		if list.Special > 0 {
			return refuseKeep(http.StatusConflict, "special_files", "%s holds a device or a named pipe, which cannot be copied", f.Path)
		}
		files, size, _ := list.Size()
		f.Files, f.Bytes, f.AtLeast = max(files, f.Files), max(size, f.Bytes), !list.Complete
		if list.Complete {
			f.Files, f.Bytes = files, size
		}
		total += f.Bytes
	}
	maxBytes, _ := rt.transferLimits(ctx)
	if total > maxBytes {
		return refuseKeep(http.StatusConflict, "too_large", "the files are %s, above the limit of %s for one copy (setting %s)", humanBytes(total), humanBytes(maxBytes), runtimesettings.KeyVolumesTransferMaxBytes)
	}
	free, err := rt.unsavedFreeBytes()
	if err != nil {
		rt.logger.Warn("api: keep files: free disk unknown", slog.String("error", err.Error()))
		return refuseKeep(http.StatusServiceUnavailable, "disk_unknown", "could not read the free disk space, so nothing is copied")
	}
	// One staged copy and the volume exist at the same time.
	plan.NeedBytes, plan.FreeBytes = 2*total+rt.keepMargin(ctx), free
	if plan.NeedBytes > free {
		return refuseKeep(http.StatusConflict, "no_disk_space", "not enough free disk space: the copy needs %s and %s is free", humanBytes(plan.NeedBytes), humanBytes(free))
	}
	return nil
}

func (rt *Router) keepMargin(ctx context.Context) int64 {
	return int64(rt.unsavedSettings().Limit(ctx, runtimesettings.KeyUnsavedFreeMarginMB)) << 20
}

func (rt *Router) explainKeep(ctx context.Context, svc store.DesiredService, s unsavedScan, plan *keepPlan) *keepBlock {
	note := func(code, format string, a ...any) {
		plan.Notes = append(plan.Notes, keepNote{Code: code, Message: fmt.Sprintf(format, a...)})
	}
	note("offline", "The app is stopped while its files are copied, so no write is missed. It starts again right after.")
	note("old_files", "The old container and its files are deleted as soon as the volume is part of the app. From then on the volume holds the only copy.")
	note("hides_image", "A volume hides files that a newer image ships in the same folder.")
	if plan.Pending > 0 {
		note("pending_changes", "This app has %d saved changes that are not live yet. The restart makes them live: %s.", plan.Pending, strings.Join(plan.PendingKeys, "; "))
	}
	note("not_copied", "File capabilities, extended attributes and setuid or setgid bits of files are not copied. Names, owners, modes and contents are.")
	if s.Report.Incomplete() {
		note("incomplete", "Not every file could be looked at, so the restart may delete files that are not listed here.")
	}
	if plan.OtherFiles > 0 {
		note("other_files", "%d other changed files look like start-up, cache or system files and are not kept.", plan.OtherFiles)
	}
	owner, err := rt.composeOwnerOf(ctx, svc)
	if err != nil {
		rt.logger.Error("api: keep files: compose owner failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
		return refuseKeep(http.StatusServiceUnavailable, "state_unknown", "could not check whether a compose file declares this app, retry later")
	}
	plan.Declare = keepDeclarations(svc.Name, owner, plan.Folders)
	note("declare", "A compose file or an app.yaml replaces the app's volumes at its next deploy. Add the lines shown to it first, or the files are left out again.")
	return nil
}

// keepDeclarations are the lines that keep the volumes after a deploy from a file.
func keepDeclarations(app, composeApp string, folders []keepFolder) []keepDeclare {
	var b strings.Builder
	if composeApp != "" {
		fmt.Fprintf(&b, "services:\n  %s:\n    volumes:\n", strings.TrimPrefix(app, composeApp+"-"))
		for _, f := range folders {
			fmt.Fprintf(&b, "      - %q\n", f.Volume+":"+f.Path)
		}
		b.WriteString("volumes:\n")
		for _, f := range folders {
			fmt.Fprintf(&b, "  %s:\n", f.Volume)
		}
		return []keepDeclare{{File: "compose.yaml", Text: b.String()}}
	}
	b.WriteString("volumes:\n")
	for _, f := range folders {
		fmt.Fprintf(&b, "  - name: %s\n    path: %q\n", f.Volume, f.Path)
	}
	return []keepDeclare{{File: "app.yaml", Text: b.String()}}
}

func unsavedBlockedText(code string) string {
	switch code {
	case unsaveddata.BlockedRoot, unsaveddata.BlockedSystem:
		return "it is a system folder"
	case unsaveddata.BlockedWorkdir, unsaveddata.BlockedCode:
		return "it holds the app's own code, which a volume would freeze at today's version"
	case unsaveddata.BlockedSymlink:
		return "it is a link to another folder"
	case unsaveddata.BlockedHasMount:
		return "another mount is inside it"
	default:
		return "a mount already covers it"
	}
}

// keepSettingsMark digests the env, secret and container settings as they are saved now. It only ever leaves
// the server inside a keyed hash. The image is left out: the copy belongs to the app, not to one version.
func (rt *Router) keepSettingsMark(ctx context.Context, svc store.DesiredService) (string, error) {
	env, unresolved := rt.desiredEnvHashes(ctx, svc)
	slices.Sort(unresolved)
	raw, err := json.Marshal(map[string]any{
		"env": env, "unresolved": unresolved, "fields": store.AppliedFields(svc), "vault": svc.VaultEnv,
		"database": svc.DatabaseAttachment, "storage": svc.StorageTargetID,
	})
	if err != nil {
		return "", fmt.Errorf("read the app's settings: %w", err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// keepPlanHash binds a confirmation to the state shown: container, volumes, folders, what is lost and
// what goes live. Sizes are left out, a running app changes them all the time.
func (rt *Router) keepPlanHash(p keepPlan) string {
	bound := struct {
		App, Container, Image, Node string
		Now                         []keepVolume
		New                         []store.ServiceVolume
		Lost                        []string
		Pending                     int
		PendingKeys                 []string
		Settings                    string
	}{App: p.App, Container: p.containerID, Image: p.Image, Node: p.nodeID, Now: p.VolumesNow, New: p.volumes, Pending: p.Pending, PendingKeys: p.PendingKeys, Settings: p.settings}
	for _, f := range p.Lost {
		bound.Lost = append(bound.Lost, f.Path)
	}
	raw, err := json.Marshal(bound)
	if err != nil {
		return ""
	}
	return rt.keepMAC("keep-files-plan", raw)
}

func (rt *Router) keepMAC(purpose string, raw []byte) string {
	mac := hmac.New(sha256.New, rt.sec.alertKey)
	mac.Write([]byte(purpose + "\x00"))
	mac.Write(raw)
	return hex.EncodeToString(mac.Sum(nil))
}

// handlePlanKeepUnsavedData shows what keeping the files would do, and changes nothing.
//
// Query: path (repeatable, default every folder found), volume (repeatable, in the order of path) and leave_others=true.
func (rt *Router) handlePlanKeepUnsavedData(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.loadUnsavedApp(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	paths, names := q["path"], q["volume"]
	if len(names) > len(paths) {
		writeError(w, http.StatusBadRequest, "give a path for every volume name")
		return
	}
	req := keepRequest{LeaveOthers: q.Get("leave_others") == "true"}
	for i, p := range paths {
		f := keepRequestFolder{Path: p}
		if i < len(names) {
			f.Volume = names[i]
		}
		req.Folders = append(req.Folders, f)
	}
	plan, no := rt.planKeep(r.Context(), *svc, req)
	if no != nil {
		no.write(w)
		return
	}
	writeJSON(w, http.StatusOK, keepPlanResource{Plan: plan, Hash: rt.keepPlanHash(plan)})
}
