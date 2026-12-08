package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"sort"
	"time"

	"github.com/glincker/levelrail/internal/containerdiff"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// Summary states. None of them says a container is clean.
const (
	changesSuspicious     = "suspicious"
	changesIncomplete     = "incomplete"
	changesNothingFlagged = "nothing_flagged"
)

type containerChangesResource struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	containerdiff.Report
}

type appContainerChangesResource struct {
	App        string                     `json:"app"`
	Status     string                     `json:"status"`
	Suspicious int                        `json:"suspicious"`
	Unchecked  int                        `json:"unchecked"`
	Containers []containerChangesResource `json:"containers"`
}

// handleGetAppContainerChanges handles GET /api/v1/apps/{name}/container-changes:
// paths each running replica changed since it was created from its image.
func (rt *Router) handleGetAppContainerChanges(w http.ResponseWriter, r *http.Request) {
	// ref: 9d013baf99b7
	name := r.PathValue("name")
	svc, ok := rt.loadExecApp(w, r, name)
	if !ok {
		return
	}
	if rt.refuseK8sTargetLocalAction(w, r, name, "inspect") || rt.refuseStaticSiteAction(w, r, name, "inspect") {
		return
	}
	if !rt.isLocalNode(svc.NodeID) {
		writeError(w, http.StatusNotImplemented, "container changes are not supported on remote nodes yet")
		return
	}
	differ, ok := rt.containers.(docker.ContainerDiffer)
	if !ok {
		writeError(w, http.StatusNotImplemented, "container changes are not available on this control plane")
		return
	}

	settings := rt.runtimeSettings
	if settings == nil {
		settings = runtimesettings.New(nil, os.LookupEnv)
	}
	timeout := time.Duration(settings.Limit(r.Context(), runtimesettings.KeyContainerChangesTimeout)) * time.Second
	limits := containerdiff.Limits{
		MaxEntries: settings.Limit(r.Context(), runtimesettings.KeyContainerChangesMaxEntries),
		MaxStats:   settings.Limit(r.Context(), runtimesettings.KeyContainerChangesMaxStats),
		MaxChanges: settings.Limit(r.Context(), runtimesettings.KeyContainerChangesMaxRaw),
		CodeRoots:  settings.List(r.Context(), runtimesettings.KeyContainerChangesCodeRoots),
	}
	deadline := time.Now().Add(timeout)
	ctx, cancel := context.WithDeadline(r.Context(), deadline)
	defer cancel()

	states, err := rt.containers.ListByPrefix(ctx, svc.Name+"-")
	if err != nil {
		rt.logger.Error("api: container changes: list failed", slog.String("name", name), slog.String("error", err.Error()))
		writeError(w, http.StatusBadGateway, "could not list the app's containers")
		return
	}
	running := make([]docker.ContainerState, 0, len(states))
	for _, s := range states {
		if s.Running && application.OwnsContainer(svc.Name, s.Name) {
			running = append(running, s)
		}
	}
	if len(running) == 0 {
		writeError(w, http.StatusConflict, "app has no running container")
		return
	}
	sort.Slice(running, func(i, j int) bool { return running[i].Name < running[j].Name })
	// Current replicas plus a previous release still draining.
	if limit := max(svc.Replicas, 1) * 2; len(running) > limit {
		running = running[:limit]
	}

	out := appContainerChangesResource{App: svc.Name, Containers: make([]containerChangesResource, 0, len(running))}
	for _, s := range running {
		rep, err := rt.sharedContainerReport(r.Context(), differ, s.ID, limits, deadline)
		if err != nil {
			rt.logger.Error("api: container changes: diff failed", slog.String("name", name), slog.String("error", err.Error()))
			writeError(w, http.StatusBadGateway, "could not read the container's changes")
			return
		}
		out.Suspicious += rep.Suspicious
		out.Unchecked += rep.Unchecked
		out.Containers = append(out.Containers, containerChangesResource{ID: shortContainerID(s.ID), Name: s.Name, Report: rep})
	}
	switch {
	case out.Suspicious > 0:
		out.Status = changesSuspicious
	case out.Unchecked > 0:
		out.Status = changesIncomplete
	default:
		out.Status = changesNothingFlagged
	}
	writeJSON(w, http.StatusOK, out)
}

// sharedContainerReport collapses concurrent requests for one container into one
// diff. The shared run is detached so one caller leaving does not cancel the rest.
func (rt *Router) sharedContainerReport(ctx context.Context, differ docker.ContainerDiffer, id string, limits containerdiff.Limits, deadline time.Time) (containerdiff.Report, error) {
	key := fmt.Sprintf("%s/%+v", id, limits)
	ch := rt.containerChanges.DoChan(key, func() (any, error) {
		runCtx, cancel := context.WithDeadline(context.WithoutCancel(ctx), deadline)
		defer cancel()
		return analyzeContainer(runCtx, differ, id, limits)
	})
	select {
	case <-ctx.Done():
		return containerdiff.Report{}, ctx.Err()
	case res := <-ch:
		rep, ok := res.Val.(containerdiff.Report)
		if res.Err != nil || !ok {
			return containerdiff.Report{}, fmt.Errorf("analyze container: %w", res.Err)
		}
		return rep, nil
	}
}

func analyzeContainer(ctx context.Context, differ docker.ContainerDiffer, id string, limits containerdiff.Limits) (containerdiff.Report, error) {
	layout, err := differ.ContainerLayout(ctx, id)
	if err != nil {
		return containerdiff.Report{}, err
	}
	raw, err := differ.ContainerFileChanges(ctx, id)
	if err != nil {
		return containerdiff.Report{}, err
	}
	changes := make([]containerdiff.Change, 0, len(raw))
	for _, c := range raw {
		changes = append(changes, containerdiff.Change{Path: c.Path, Kind: string(c.Kind)})
	}
	stat := func(ctx context.Context, path string) (containerdiff.FileStat, error) {
		st, err := differ.StatContainerPath(ctx, id, path)
		return containerdiff.FileStat{Mode: st.Mode, LinkTarget: st.LinkTarget}, err
	}
	return containerdiff.Analyze(ctx, changes, containerdiff.Layout{Mounts: layout.MountTargets, WorkingDir: layout.WorkingDir}, stat, limits), nil
}
