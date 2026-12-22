package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/adopt"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// adoptNotesKind keys in-place adoption records in the shared notes table, so no new table is needed.
const adoptNotesKind = "adopted"

type adoptInPlaceRequest struct {
	Apply bool `json:"apply"`
	// Name limits the call to one stack, by stack or container name.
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

type adoptNotesRecords struct {
	notes resourceNotesStore
}

func (s adoptNotesRecords) Put(ctx context.Context, r adopt.Record) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return s.notes.SetResourceNotes(ctx, adoptNotesKind, r.Name, store.ResourceNotes{Description: "adopted in place", Notes: string(b), UpdatedBy: "adopt"})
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
	ctx, cancel := context.WithTimeout(r.Context(), envDuration(envAdoptTimeout, defaultAdoptTimeout))
	defer cancel()
	runtime, hosts, err := rt.adoptHostContainers(ctx)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "docker is not available on this control plane")
		return
	}
	resp := adoptInPlaceResponse{Plan: adopt.PlanInPlace(adopt.Build(hosts))}
	if req.Name != "" {
		resp.Plan = adopt.PlanInPlaceFor(adopt.Build(hosts), req.Name)
		if len(resp.Plan.Records) == 0 {
			writeError(w, http.StatusNotFound, "no unmanaged container or stack named "+req.Name)
			return
		}
	}
	if req.Apply {
		notes := rt.resourceNotes()
		if notes == nil {
			writeError(w, http.StatusNotImplemented, "adoption records are not available on this server")
			return
		}
		res, err := adopt.ApplyInPlace(ctx, adoptHostView{rt: rt, runtime: runtime}, adoptNotesRecords{notes: notes}, resp.Plan)
		if err != nil {
			rt.internalError(w, "api: adopt in place failed", err)
			return
		}
		resp.Result = &res
	}
	writeJSON(w, http.StatusOK, resp)
}

// markAdopted flags the stacks already recorded as managed where they are.
func (rt *Router) markAdopted(ctx context.Context, rep *adopt.Report) {
	notes := rt.resourceNotes()
	if notes == nil {
		return
	}
	for i := range rep.Candidates {
		n, err := notes.GetResourceNotes(ctx, adoptNotesKind, rep.Candidates[i].Name)
		if err != nil {
			rt.logger.Warn("api: adopt discovery: read record failed", slog.String("error", err.Error()))
			continue
		}
		rep.Candidates[i].Adopted = n.Notes != ""
	}
}

// handleAdoptInPlaceExport renders the move-back compose files of an adopted stack.
func (rt *Router) handleAdoptInPlaceExport(w http.ResponseWriter, r *http.Request) {
	if !rt.adoptFolderCaller(w, r) {
		return
	}
	notes, app := rt.resourceNotes(), r.URL.Query().Get("app")
	if notes == nil || app == "" {
		writeError(w, http.StatusBadRequest, "app is required")
		return
	}
	n, err := notes.GetResourceNotes(r.Context(), adoptNotesKind, app)
	if err != nil {
		rt.internalError(w, "api: adopt export: read record failed", err)
		return
	}
	var rec adopt.Record
	if n.Notes == "" || json.Unmarshal([]byte(n.Notes), &rec) != nil {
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
