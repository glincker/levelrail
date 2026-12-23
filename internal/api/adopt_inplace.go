package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/adopt"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type adoptInPlaceRequest struct {
	Apply bool `json:"apply"`
	// Name limits the call to one stack, by candidate ID, stack name or container name.
	Name string `json:"name,omitempty"`
}

type adoptInPlaceResponse struct {
	Plan   adopt.InPlacePlan    `json:"plan"`
	Result *adopt.InPlaceResult `json:"result,omitempty"`
}

type adoptExportFile struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

type adoptExportResponse struct {
	App   string            `json:"app"`
	Files []adoptExportFile `json:"files"`
}

// adoptHostView reads the host through the local Docker runtime and never mutates it.
type adoptHostView struct {
	rt      *Router
	runtime docker.Runtime
}

func (h adoptHostView) List(ctx context.Context) ([]docker.HostContainer, error) {
	// ref: 069c87ab9706
	_, hosts, err := h.rt.adoptHostContainers(ctx)
	return hosts, err
}

func (h adoptHostView) StartStamp(ctx context.Context, id string) (string, error) {
	insp, ok := h.runtime.(docker.ExitStateInspector)
	if !ok {
		return "", fmt.Errorf("start time is not readable on this runtime")
	}
	st, err := insp.InspectExitState(ctx, id)
	if err != nil {
		return "", err
	}
	if st == nil {
		return "", fmt.Errorf("container %s not found", id)
	}
	return fmt.Sprintf("%s/%d", st.StartedAt.UTC().Format("2006-01-02T15:04:05.000000000Z"), st.RestartCount), nil
}

// externalAppRecords keeps an in-place adoption as an external app.
type externalAppRecords struct{ store ExternalAppStore }

func (s externalAppRecords) Put(ctx context.Context, r adopt.Record) error {
	if len(r.Containers) == 0 {
		return adopt.ErrNotAdoptable
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	a := store.ExternalApp{Name: r.Name, ComposeProject: r.Containers[0].ComposeProject, Record: string(b)}
	if a.ComposeProject == "" {
		a.ContainerName = strings.TrimPrefix(r.Containers[0].Name, "/")
	}
	return s.store.PutExternalApp(ctx, a)
}

// handleAdoptInPlace plans, or with apply records, in-place adoption of running stacks. No container is touched.
func (rt *Router) handleAdoptInPlace(w http.ResponseWriter, r *http.Request) {
	if !rt.adoptFolderCaller(w, r) {
		return
	}
	req, ok := decodeJSON[adoptInPlaceRequest](w, r, 1<<10)
	if !ok {
		return
	}
	rt.adoptInPlace(w, r, req)
}

// adoptInPlace is shared by the adopt and claim routes. The caller has already been authorized.
func (rt *Router) adoptInPlace(w http.ResponseWriter, r *http.Request, req adoptInPlaceRequest) {
	ctx, cancel := context.WithTimeout(r.Context(), envDuration(envAdoptTimeout, defaultAdoptTimeout))
	defer cancel()
	runtime, hosts, err := rt.adoptHostContainers(ctx)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "docker is not available on this control plane")
		return
	}
	own := adopt.FindOwn(hosts, readSelf())
	resp := adoptInPlaceResponse{Plan: own.Skip(adopt.PlanInPlace(adopt.Build(hosts)))}
	if req.Name != "" {
		if resp.Plan, err = adopt.PlanInPlaceFor(adopt.Build(hosts), req.Name); err != nil {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		if len(resp.Plan.Records) == 0 {
			writeError(w, http.StatusNotFound, "no unmanaged container or stack named "+req.Name)
			return
		}
		if err := own.Refuse(resp.Plan.Records[0].Containers); err != nil {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
	}
	if req.Apply {
		res, err := adopt.ApplyInPlace(ctx, adoptHostView{rt: rt, runtime: runtime}, externalAppRecords{store: rt.externalApps}, resp.Plan)
		if errors.Is(err, store.ErrExternalAppExists) {
			writeError(w, http.StatusConflict, "an external app with this name already points at other containers; release it first")
			return
		}
		if err != nil {
			rt.internalError(w, "api: adopt in place failed", err)
			return
		}
		resp.Result = &res
	}
	writeJSON(w, http.StatusOK, resp)
}

// markAdopted flags the stacks already kept as external apps.
func (rt *Router) markAdopted(ctx context.Context, rep *adopt.Report) {
	if rt.externalApps == nil {
		return
	}
	apps, err := rt.externalApps.ListExternalApps(ctx)
	if err != nil {
		rt.logger.Warn("api: adopt discovery: read external apps failed", slog.String("error", err.Error()))
		return
	}
	for i := range rep.Candidates {
		c := rep.Candidates[i].Containers[0]
		for _, a := range apps {
			match := a.ComposeProject == c.ComposeProject
			if c.ComposeProject == "" {
				match = match && a.ContainerName == strings.TrimPrefix(c.Name, "/")
			}
			rep.Candidates[i].Adopted = rep.Candidates[i].Adopted || match
		}
	}
}

// handleAdoptInPlaceExport renders the move-back compose files of an adopted stack.
func (rt *Router) handleAdoptInPlaceExport(w http.ResponseWriter, r *http.Request) {
	if !rt.adoptFolderCaller(w, r) {
		return
	}
	app := r.URL.Query().Get("app")
	if app == "" {
		writeError(w, http.StatusBadRequest, "app is required")
		return
	}
	ext, err := rt.externalApps.GetExternalApp(r.Context(), app)
	if err != nil && !errors.Is(err, store.ErrExternalAppNotFound) {
		rt.internalError(w, "api: adopt export: read record failed", err)
		return
	}
	var rec adopt.Record
	if err != nil || json.Unmarshal([]byte(ext.Record), &rec) != nil {
		writeError(w, http.StatusNotFound, "no in-place adoption named "+app)
		return
	}
	files, err := adopt.MoveBack(rec)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	resp := adoptExportResponse{App: app, Files: []adoptExportFile{}}
	for _, f := range files {
		resp.Files = append(resp.Files, adoptExportFile{Name: f.Name, Content: string(f.Content)})
	}
	writeJSON(w, http.StatusOK, resp)
}
