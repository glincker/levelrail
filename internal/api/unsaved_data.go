package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/diskfree"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/unsaveddata"
)

// States of one app's check. "none" is only given when everything was looked at.
const (
	unsavedFound      = "found"
	unsavedNone       = "none"
	unsavedIncomplete = "incomplete"
	// unsavedSetAside: nothing looks like data, but changed files were left out that could be.
	unsavedSetAside   = "set_aside"
	unsavedNotChecked = "not_checked"
)

const (
	unsavedCodeRemote      = "other_server"
	unsavedCodeUnsupported = "engine_unsupported"
	unsavedCodeStatic      = "static_site"
	unsavedCodeCluster     = "cluster"
	unsavedCodeNotRunning  = "not_running"
	unsavedCodeUnreadable  = "unreadable"
	unsavedCodeWaiting     = "waiting"
)

// kindUnsavedAppData is the inbox kind for apps whose files the next deploy deletes.
const kindUnsavedAppData = attention.KindUnsavedAppData

// unsavedState caches checks and remembers keep runs. The zero value is ready to use.
type unsavedState struct {
	mu       sync.Mutex
	scans    map[string]unsavedScan
	runs     map[string]*unsavedRun
	flight   singleflight.Group
	passing  bool
	lastPass time.Time
	// recovering holds the apps a background loop is trying to finish.
	recovering map[string]bool
	// free overrides the disk read, for tests.
	free func() (int64, error)
}

// unsavedScan is one finished check. Release ties it to the container it looked at.
type unsavedScan struct {
	Release   string
	Status    string
	Code      string
	Reason    string
	Container docker.ContainerState
	Owned     int
	Info      docker.DataInfo
	Report    unsaveddata.Report
	At        time.Time
}

func (s unsavedScan) bytes() (total int64, atLeast bool) {
	// ref: 221568f17157
	for _, f := range slices.Concat(s.Report.Folders, s.Report.Blocked) {
		total += f.Bytes
		atLeast = atLeast || f.AtLeast
	}
	return total, atLeast
}

func (s unsavedScan) folders() int { return len(s.Report.Folders) + len(s.Report.Blocked) }

type unsavedFolderResource struct {
	Path      string `json:"path"`
	Reason    string `json:"reason"`
	Files     int    `json:"files"`
	Bytes     int64  `json:"bytes"`
	AtLeast   bool   `json:"at_least"`
	LastWrite string `json:"last_write,omitempty"`
	Blocked   string `json:"blocked,omitempty"`
}

type unsavedDataResource struct {
	App        string                  `json:"app"`
	Status     string                  `json:"status"`
	Code       string                  `json:"code,omitempty"`
	Reason     string                  `json:"reason,omitempty"`
	Summary    string                  `json:"summary"`
	CheckedAt  string                  `json:"checked_at,omitempty"`
	Bytes      int64                   `json:"bytes"`
	AtLeast    bool                    `json:"at_least"`
	Folders    []unsavedFolderResource `json:"folders"`
	Blocked    []unsavedFolderResource `json:"blocked"`
	OtherFiles int                     `json:"other_files"`
	// AsideFiles are left out files that are no cache, log or temporary file, AsideIn the folders most are in.
	AsideFiles  int         `json:"aside_files"`
	AsideIn     []string    `json:"aside_in"`
	Unchecked   int         `json:"unchecked"`
	CanKeep     bool        `json:"can_keep"`
	RefusedCode string      `json:"refused_code,omitempty"`
	Refused     string      `json:"refused,omitempty"`
	Run         *unsavedRun `json:"run,omitempty"`
	// GiveUpHash confirms starting a held app without its files. It is only set when nothing else can end the hold.
	GiveUpHash string `json:"give_up_hash,omitempty"`
}

// unsavedFleetItem names no folder or file, so plain read access is enough for it.
type unsavedFleetItem struct {
	App       string `json:"app"`
	Status    string `json:"status"`
	Code      string `json:"code,omitempty"`
	Folders   int    `json:"folders"`
	Bytes     int64  `json:"bytes"`
	AtLeast   bool   `json:"at_least"`
	CheckedAt string `json:"checked_at,omitempty"`
}

type unsavedFleetResource struct {
	Items      []unsavedFleetItem `json:"items"`
	Found      int                `json:"found"`
	NotChecked int                `json:"not_checked"`
	Checking   bool               `json:"checking"`
}

func (rt *Router) unsavedSettings() *runtimesettings.Service {
	if rt.runtimeSettings == nil {
		return runtimesettings.New(nil, os.LookupEnv)
	}
	return rt.runtimeSettings
}

func unsavedRelease(svc store.DesiredService) string {
	return application.ContainerName(svc.Name, application.NameImage(svc), svc.RestartNonce)
}

// unsavedUnsupported says why an app's container cannot be looked at. It must never read as "nothing found".
func (rt *Router) unsavedUnsupported(ctx context.Context, svc store.DesiredService) (code, reason string) {
	if _, onCluster := rt.appK8sTargetOf(ctx, svc.Name); onCluster {
		return unsavedCodeCluster, "not checked: this app runs on a Kubernetes cluster"
	}
	if rt.isStaticSiteApp(ctx, svc.Name) {
		return unsavedCodeStatic, "not checked: a static site has no container of its own"
	}
	if !rt.isLocalNode(svc.NodeID) {
		return unsavedCodeRemote, "not checked: this app runs on another server, and its files can only be read on the control plane's own server"
	}
	_, canDiff := rt.containers.(docker.ContainerDiffer)
	_, canInspect := rt.containers.(docker.ContainerDataInspector)
	_, canCopy := rt.containers.(docker.ArchiveRuntime)
	if !canDiff || !canInspect || !canCopy {
		return unsavedCodeUnsupported, "not checked: container files cannot be read on this control plane"
	}
	if rt.dockerPinger != nil && rt.detectRuntimeInfo(ctx).Kind == docker.RuntimeKindPodman {
		return unsavedCodeUnsupported, "not checked: this check needs Docker and this server runs Podman"
	}
	return "", ""
}

// unsavedReader reads one container for the classifier.
type unsavedReader struct {
	differ  docker.ContainerDiffer
	archive docker.ArchiveRuntime
	id      string
	maxScan int64
}

func (u unsavedReader) Stat(ctx context.Context, path string) (unsaveddata.Stat, error) {
	st, err := u.differ.StatContainerPath(ctx, u.id, path)
	return unsaveddata.Stat{Mode: st.Mode, Size: st.Size, ModTime: st.ModTime, LinkTarget: st.LinkTarget}, err
}

func (u unsavedReader) ListVolume(ctx context.Context, path string) (unsaveddata.VolumeListing, error) {
	return listContainerFolder(ctx, u.archive, u.id, path, u.maxScan)
}

func listContainerFolder(ctx context.Context, archive docker.ArchiveRuntime, id, path string, maxBytes int64) (unsaveddata.VolumeListing, error) {
	rc, _, err := archive.CopyFromContainer(ctx, id, path, 0)
	if err != nil {
		return unsaveddata.VolumeListing{}, err
	}
	defer func() { _ = rc.Close() }()
	return unsaveddata.List(ctx, rc, path, maxBytes)
}

// scanUnsaved reads the app's container once. It never reads file contents into the result.
func (rt *Router) scanUnsaved(ctx context.Context, svc store.DesiredService) unsavedScan {
	out := unsavedScan{Release: unsavedRelease(svc), Status: unsavedNotChecked, At: time.Now()}
	if out.Code, out.Reason = rt.unsavedUnsupported(ctx, svc); out.Code != "" {
		return out
	}
	unreadable := func(what string, err error) unsavedScan {
		rt.logger.Warn("api: unsaved data: "+what+" failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
		out.Code, out.Reason = unsavedCodeUnreadable, "not checked: the container could not be read, try again"
		return out
	}
	set := rt.unsavedSettings()
	ctx, cancel := context.WithTimeout(ctx, time.Duration(set.Limit(ctx, runtimesettings.KeyContainerChangesTimeout))*time.Second)
	defer cancel()
	states, err := rt.containers.ListByPrefix(ctx, svc.Name+"-")
	if err != nil {
		return unreadable("list", err)
	}
	var running []docker.ContainerState
	for _, s := range states {
		if application.OwnsContainer(svc.Name, s.Name) {
			out.Owned++
			if s.Running {
				running = append(running, s)
			}
		}
	}
	if len(running) == 0 {
		out.Code, out.Reason = unsavedCodeNotRunning, "not checked: the app has no running container"
		return out
	}
	// The newest one is the release that serves. Copies are never merged.
	out.Container = slices.MaxFunc(running, func(a, b docker.ContainerState) int { return a.Created.Compare(b.Created) })
	id := out.Container.ID
	inspector := rt.containers.(docker.ContainerDataInspector) //nolint:forcetypeassert // checked by unsavedUnsupported
	if out.Info, err = inspector.ContainerDataInfo(ctx, id); err != nil {
		return unreadable("inspect", err)
	}
	if out.Report, err = rt.analyzeContainer(ctx, id, out.Info); err != nil {
		return unreadable("diff", err)
	}
	switch {
	case out.folders() > 0:
		out.Status = unsavedFound
	case out.Report.Incomplete():
		out.Status = unsavedIncomplete
	case out.Report.Aside > 0:
		out.Status = unsavedSetAside
	default:
		out.Status = unsavedNone
	}
	return out
}

// analyzeContainer compares a container with its image. It works on a stopped one too.
func (rt *Router) analyzeContainer(ctx context.Context, id string, info docker.DataInfo) (unsaveddata.Report, error) {
	differ, okDiff := rt.containers.(docker.ContainerDiffer)
	archive, okCopy := rt.containers.(docker.ArchiveRuntime)
	if !okDiff || !okCopy {
		return unsaveddata.Report{}, errors.New("container files cannot be read on this control plane")
	}
	set := rt.unsavedSettings()
	raw, err := differ.ContainerFileChanges(ctx, id)
	if err != nil {
		return unsaveddata.Report{}, fmt.Errorf("compare the container with its image: %w", err)
	}
	c := unsaveddata.Container{Image: info.Image, WorkingDir: info.WorkingDir, Created: info.Created, Started: info.Started}
	for _, ch := range raw {
		c.Changes = append(c.Changes, unsaveddata.Change{Path: ch.Path, Kind: string(ch.Kind)})
	}
	for _, m := range info.Mounts {
		c.Mounts = append(c.Mounts, unsaveddata.Mount{Path: m.Destination, Anonymous: m.Anonymous})
	}
	return unsaveddata.Analyze(ctx, c, unsavedReader{
		differ: differ, archive: archive, id: id, maxScan: int64(set.Limit(ctx, runtimesettings.KeyUnsavedVolumeScanMB)) << 20,
	}, unsaveddata.Limits{
		MaxChanges: set.Limit(ctx, runtimesettings.KeyContainerChangesMaxRaw),
		MaxStats:   set.Limit(ctx, runtimesettings.KeyContainerChangesMaxStats),
		CodeRoots:  set.List(ctx, runtimesettings.KeyContainerChangesCodeRoots),
		Ignored:    set.List(ctx, runtimesettings.KeyUnsavedIgnoredPaths),
		StartGrace: time.Duration(set.Limit(ctx, runtimesettings.KeyUnsavedStartGrace)) * time.Second,
	}), nil
}

func (rt *Router) cachedUnsaved(svc store.DesiredService) (unsavedScan, bool) {
	rt.unsaved.mu.Lock()
	defer rt.unsaved.mu.Unlock()
	s, ok := rt.unsaved.scans[svc.Name]
	// A new release means another container, so an older result says nothing about it.
	return s, ok && s.Release == unsavedRelease(svc)
}

func (rt *Router) forgetUnsaved(app string) {
	rt.unsaved.mu.Lock()
	defer rt.unsaved.mu.Unlock()
	delete(rt.unsaved.scans, app)
}

// unsavedScanOf answers from the cache or reads the container. Concurrent callers share one read,
// which is detached so that one of them leaving does not cancel it for the rest.
func (rt *Router) unsavedScanOf(ctx context.Context, svc store.DesiredService, refresh bool) (unsavedScan, error) {
	ttl := time.Duration(rt.unsavedSettings().Limit(ctx, runtimesettings.KeyUnsavedCacheMinutes)) * time.Minute
	if s, ok := rt.cachedUnsaved(svc); ok && !refresh && time.Since(s.At) < ttl {
		return s, nil
	}
	ch := rt.unsaved.flight.DoChan(svc.Name+"/"+unsavedRelease(svc), func() (any, error) {
		s := rt.scanUnsaved(context.WithoutCancel(ctx), svc)
		rt.unsaved.mu.Lock()
		defer rt.unsaved.mu.Unlock()
		if rt.unsaved.scans == nil {
			rt.unsaved.scans = map[string]unsavedScan{}
		}
		rt.unsaved.scans[svc.Name] = s
		return s, nil
	})
	select {
	case <-ctx.Done():
		return unsavedScan{}, ctx.Err()
	case res := <-ch:
		s, ok := res.Val.(unsavedScan)
		if !ok {
			return unsavedScan{}, errors.New("read the app's container")
		}
		return s, nil
	}
}

func unsavedFolders(in []unsaveddata.Folder) []unsavedFolderResource {
	out := make([]unsavedFolderResource, 0, len(in))
	for _, f := range in {
		r := unsavedFolderResource{Path: f.Path, Reason: f.Reason, Files: f.Files, Bytes: f.Bytes, AtLeast: f.AtLeast, Blocked: f.Blocked}
		if !f.LastWrite.IsZero() {
			r.LastWrite = f.LastWrite.UTC().Format(time.RFC3339)
		}
		out = append(out, r)
	}
	return out
}

func unsavedSummary(app string, s unsavedScan) string {
	total, atLeast := s.bytes()
	size := humanBytes(total)
	if atLeast {
		size = "at least " + size
	}
	switch s.Status {
	case unsavedFound:
		all := slices.Concat(s.Report.Folders, s.Report.Blocked)
		where := all[0].Path
		if len(all) > 1 {
			where = fmt.Sprintf("%d folders", len(all))
		}
		return fmt.Sprintf("%s keeps %s in %s that the next deploy or restart deletes, because no volume is mounted there.", app, size, where)
	case unsavedNone:
		return app + " has no files of its own outside its volumes."
	case unsavedIncomplete:
		return "Nothing was found, but not every file could be looked at."
	case unsavedSetAside:
		return fmt.Sprintf("Nothing looks like data, but %d changed files were set aside as start-up, code or system files, most of them in %s. The next deploy deletes them.", s.Report.Aside, strings.Join(s.Report.AsideIn, ", "))
	default:
		return s.Reason
	}
}

func (rt *Router) unsavedResource(ctx context.Context, svc store.DesiredService, s unsavedScan) unsavedDataResource {
	total, atLeast := s.bytes()
	out := unsavedDataResource{
		App: svc.Name, Status: s.Status, Code: s.Code, Reason: s.Reason, Summary: unsavedSummary(svc.Name, s),
		CheckedAt: s.At.UTC().Format(time.RFC3339), Bytes: total, AtLeast: atLeast,
		Folders: unsavedFolders(s.Report.Folders), Blocked: unsavedFolders(s.Report.Blocked),
		OtherFiles: s.Report.Other, Unchecked: s.Report.Unchecked, AsideFiles: s.Report.Aside,
		AsideIn: append([]string{}, s.Report.AsideIn...), Run: rt.unsavedRunView(svc),
	}
	out.GiveUpHash = rt.giveUpHash(svc)
	if s.Status != unsavedFound {
		return out
	}
	if no := rt.keepRefusal(ctx, svc, ""); no != nil {
		out.RefusedCode, out.Refused = no.Code, no.Message
	} else if len(s.Report.Folders) == 0 {
		out.RefusedCode, out.Refused = "folder_blocked", "no volume can go over the folders found, see why at each one"
	} else {
		out.CanKeep = true
	}
	return out
}

func (rt *Router) loadUnsavedApp(w http.ResponseWriter, r *http.Request) (*store.DesiredService, bool) {
	name := r.PathValue("name")
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return nil, false
	}
	if err != nil {
		rt.internalError(w, "api: unsaved data: load app failed", err, slog.String("name", name))
		return nil, false
	}
	return svc, true
}

// handleGetUnsavedData lists the folders an app wrote inside its container that the next deploy or restart deletes.
//
// Folder names can carry user data, so this needs read:sensitive. ?refresh=true reads the container again.
func (rt *Router) handleGetUnsavedData(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.loadUnsavedApp(w, r)
	if !ok {
		return
	}
	refresh := r.URL.Query().Get("refresh") == "true"
	if s, ok := rt.cachedUnsaved(*svc); ok && time.Since(s.At) < rt.unsavedRefreshWait(r.Context()) {
		refresh = false
	}
	s, err := rt.unsavedScanOf(r.Context(), *svc, refresh)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "the check did not finish, try again")
		return
	}
	writeJSON(w, http.StatusOK, rt.unsavedResource(r.Context(), *svc, s))
}

// handleListUnsavedData lists, for the apps the caller can read, whether the next deploy deletes files.
//
// It answers from the last background check and names no folder. ?refresh=true starts a new check.
func (rt *Router) handleListUnsavedData(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	canRead, filtered, err := rt.callerAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: unsaved data: app visibility failed", err)
		return
	}
	svcs, err := rt.listPublicApps(ctx)
	if err != nil {
		rt.internalError(w, "api: unsaved data: list apps failed", err)
		return
	}
	out := unsavedFleetResource{Items: []unsavedFleetItem{}}
	out.Checking = rt.kickUnsavedPass(ctx, r.URL.Query().Get("refresh") == "true")
	for _, svc := range svcs {
		if filtered && !canRead(svc.Name) {
			continue
		}
		it := unsavedFleetItem{App: svc.Name, Status: unsavedNotChecked, Code: unsavedCodeWaiting}
		if s, ok := rt.cachedUnsaved(svc); ok {
			it.Status, it.Code, it.Folders = s.Status, s.Code, s.folders()
			it.Bytes, it.AtLeast = s.bytes()
			it.CheckedAt = s.At.UTC().Format(time.RFC3339)
		}
		switch it.Status {
		case unsavedFound:
			out.Found++
		case unsavedNotChecked, unsavedIncomplete:
			out.NotChecked++
		}
		out.Items = append(out.Items, it)
	}
	slices.SortStableFunc(out.Items, func(a, b unsavedFleetItem) int {
		return cmp.Or(cmp.Compare(b.Bytes, a.Bytes), strings.Compare(a.App, b.App))
	})
	writeJSON(w, http.StatusOK, out)
}

// kickUnsavedPass starts one background check of all apps when the last one is old enough or force
// is set, and reports whether one is running. Nothing is read while the caller waits.
func (rt *Router) kickUnsavedPass(ctx context.Context, force bool) bool {
	every := time.Duration(rt.unsavedSettings().Limit(ctx, runtimesettings.KeyUnsavedCheckEvery)) * time.Minute
	wait := rt.unsavedRefreshWait(ctx)
	rt.unsaved.mu.Lock()
	defer rt.unsaved.mu.Unlock()
	if rt.unsaved.passing {
		return true
	}
	force = force && time.Since(rt.unsaved.lastPass) >= wait
	if rt.containers == nil || (!force && (every <= 0 || time.Since(rt.unsaved.lastPass) < every)) {
		return false
	}
	rt.unsaved.passing = true
	go rt.unsavedPass(context.WithoutCancel(ctx))
	return true
}

// unsavedPass reads one app after the other, the longest unseen first. It only fills the cache:
// every reader filters by its own caller's access.
func (rt *Router) unsavedPass(ctx context.Context) {
	defer func() {
		rt.unsaved.mu.Lock()
		rt.unsaved.passing, rt.unsaved.lastPass = false, time.Now()
		rt.unsaved.mu.Unlock()
	}()
	svcs, err := rt.listPublicApps(ctx)
	if err != nil {
		rt.logger.Warn("api: unsaved data: background check failed", slog.String("error", err.Error()))
		return
	}
	seen, known := map[string]time.Time{}, map[string]bool{}
	for _, svc := range svcs {
		known[svc.Name] = true
		if s, ok := rt.cachedUnsaved(svc); ok {
			seen[svc.Name] = s.At
		}
	}
	rt.unsaved.mu.Lock()
	for name := range rt.unsaved.scans {
		if !known[name] {
			delete(rt.unsaved.scans, name)
		}
	}
	rt.unsaved.mu.Unlock()
	slices.SortStableFunc(svcs, func(a, b store.DesiredService) int { return seen[a.Name].Compare(seen[b.Name]) })
	if n := rt.unsavedSettings().Limit(ctx, runtimesettings.KeyUnsavedAppsPerPass); len(svcs) > n {
		svcs = svcs[:n]
	}
	for _, svc := range svcs {
		if _, err := rt.unsavedScanOf(ctx, svc, true); err != nil {
			return
		}
	}
}

// unsavedDataAttentionItems raises one item per visible app whose files the next deploy deletes.
// It reads the cache only and names no folder.
func (rt *Router) unsavedDataAttentionItems(r *http.Request, abilities []string) []attention.Item {
	if !hasAbility(abilities, AbilityRead) {
		return nil
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: app visibility failed", slog.String("error", err.Error()))
		return nil
	}
	svcs, err := rt.listPublicApps(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: list apps failed", slog.String("error", err.Error()))
		return nil
	}
	rt.kickUnsavedPass(r.Context(), false)
	var items []attention.Item
	for _, svc := range svcs {
		s, ok := rt.cachedUnsaved(svc)
		if !ok || s.Status != unsavedFound || !canSee(svc.Name) {
			continue
		}
		total, _ := s.bytes()
		it := feedItem(attention.Warning, kindUnsavedAppData, svc.Name,
			fmt.Sprintf("%s written inside the container are deleted by the next deploy or restart", humanBytes(total)),
			map[string]string{"app": svc.Name, "bytes": fmt.Sprint(total)})
		it.Title = svc.Name + " keeps files that the next deploy deletes"
		it.Action = "Open the app's volumes and keep the files"
		it.Link = "/apps/" + svc.Name + "/volumes"
		items = append(items, it)
	}
	return items
}

// unsavedRefreshWait keeps a client that asks again and again from reading the engine each time.
func (rt *Router) unsavedRefreshWait(ctx context.Context) time.Duration {
	return time.Duration(rt.unsavedSettings().Limit(ctx, runtimesettings.KeyUnsavedRefreshWait)) * time.Second
}

func (rt *Router) unsavedFreeBytes() (int64, error) {
	if rt.unsaved.free != nil {
		return rt.unsaved.free()
	}
	if rt.dataDir == "" {
		return 0, errors.New("data dir is not configured")
	}
	info, err := diskfree.Stat(rt.dataDir)
	if err != nil {
		return 0, fmt.Errorf("read free disk space: %w", err)
	}
	return info.Free, nil
}
