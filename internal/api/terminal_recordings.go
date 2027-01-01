package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/termrec"
)

const (
	terminalRecordingListLimit = 200
	terminalRecordingPageSize  = 200
)

// WithTerminalRecording turns on recording and replay of terminal sessions.
func (rt *Router) WithTerminalRecording(rec *termrec.Recorder) *Router {
	rt.terminalRecording = rec
	return rt
}

// recordTerminal wraps sess when recording is on. ok is false when recording is required and cannot start.
func (rt *Router) recordTerminal(ctx context.Context, r *http.Request, svc *store.DesiredService, containerID string, sess docker.ExecSession) (out docker.ExecSession, recording, ok bool) {
	if rt.terminalRecording == nil {
		return sess, false, true
	}
	limits := rt.terminalRecording.Limits(ctx)
	if !limits.Enabled {
		return sess, false, true
	}
	incarnation, err := rt.terminalRecordingIncarnation(ctx, svc)
	var rec *termrec.Session
	if err == nil {
		rec, err = rt.terminalRecording.Start(ctx, termrec.Meta{
			AppName: svc.Name, Incarnation: incarnation, ContainerID: containerID, Actor: rt.actorForRequest(r),
			Command: strings.Join(r.URL.Query()["command"], " "),
		})
	}
	if err != nil {
		rt.logger.Error("api: terminal: recording could not start", slog.String("error", err.Error()), slog.String("name", svc.Name))
		return sess, false, !limits.Required
	}
	return termrec.Tee(sess, rec), true, true
}

// terminalRecordingIncarnation gives the app an incarnation id so a recreated app cannot read old recordings.
func (rt *Router) terminalRecordingIncarnation(ctx context.Context, svc *store.DesiredService) (string, error) {
	is, ok := rt.apps.(serviceIncarnationStore)
	if !ok || svc.Incarnation != "" {
		return svc.Incarnation, nil
	}
	id, updated, err := is.ClaimServiceIncarnation(ctx, svc.Name)
	if err != nil || updated {
		return id, err
	}
	fresh, err := rt.apps.GetDesiredService(ctx, svc.Name)
	if err != nil {
		return "", err
	}
	return fresh.Incarnation, nil
}

// sendTerminalEvent writes one control frame; a failure shows up in the pumps.
func sendTerminalEvent(ctx context.Context, conn *websocket.Conn, event terminalEvent) {
	writeCtx, cancel := context.WithTimeout(ctx, terminalWriteTimeout)
	defer cancel()
	if payload, err := json.Marshal(event); err == nil {
		_ = conn.Write(writeCtx, websocket.MessageText, payload)
	}
}

type terminalRecordingResource struct {
	ID          string     `json:"id"`
	App         string     `json:"app"`
	Actor       string     `json:"actor"`
	Command     string     `json:"command,omitempty"`
	StartedAt   time.Time  `json:"started_at"`
	EndedAt     *time.Time `json:"ended_at,omitempty"`
	ExitCode    int        `json:"exit_code"`
	Bytes       int64      `json:"bytes"`
	MaskedCount int        `json:"masked_count"`
	State       string     `json:"state"`
}

type terminalRecordingsResponse struct {
	Enabled    bool                        `json:"enabled"`
	Recordings []terminalRecordingResource `json:"recordings"`
}

type terminalRecordingChunkResource struct {
	Seq      int    `json:"seq"`
	OffsetMS int64  `json:"offset_ms"`
	Data     string `json:"data"`
}

type terminalRecordingReplayResource struct {
	Recording terminalRecordingResource        `json:"recording"`
	Chunks    []terminalRecordingChunkResource `json:"chunks"`
	NextAfter *int                             `json:"next_after,omitempty"`
	Damaged   bool                             `json:"damaged"`
}

func toTerminalRecordingResource(r store.TerminalRecording) terminalRecordingResource {
	out := terminalRecordingResource{
		ID: r.ID, App: r.AppName, Actor: r.Actor, Command: r.Command, StartedAt: r.StartedAt, ExitCode: r.ExitCode,
		Bytes: r.Bytes, MaskedCount: r.MaskedCount, State: r.State,
	}
	if !r.EndedAt.IsZero() {
		out.EndedAt = &r.EndedAt
	}
	return out
}

func (rt *Router) writeTerminalRecordings(w http.ResponseWriter, r *http.Request, rows []store.TerminalRecording) {
	out := terminalRecordingsResponse{
		Enabled:    rt.terminalRecording.Limits(r.Context()).Enabled,
		Recordings: make([]terminalRecordingResource, 0, len(rows)),
	}
	for _, row := range rows {
		out.Recordings = append(out.Recordings, toTerminalRecordingResource(row))
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) terminalRecordingReady(w http.ResponseWriter) bool {
	if rt.terminalRecording == nil {
		writeError(w, http.StatusNotImplemented, "terminal recording is not configured on this control plane")
		return false
	}
	return true
}

// handleListAppTerminalRecordings lists one app's recorded terminal sessions, newest first.
func (rt *Router) handleListAppTerminalRecordings(w http.ResponseWriter, r *http.Request) {
	if !rt.terminalRecordingReady(w) {
		return
	}
	svc, ok := rt.loadExecApp(w, r, r.PathValue("name"))
	if !ok {
		return
	}
	rows, err := rt.terminalRecording.Store().ListAppTerminalRecordings(r.Context(), svc.Name, svc.Incarnation, terminalRecordingListLimit)
	if err != nil {
		rt.internalError(w, "api: list terminal recordings failed", err, slog.String("name", svc.Name))
		return
	}
	rt.writeTerminalRecordings(w, r, rows)
}

// handleListTerminalRecordings lists recorded terminal sessions across every app.
func (rt *Router) handleListTerminalRecordings(w http.ResponseWriter, r *http.Request) {
	if !rt.terminalRecordingReady(w) {
		return
	}
	visible, err := rt.terminalRecordingVisibility(r)
	if err != nil {
		rt.internalError(w, "api: app access check failed", err)
		return
	}
	// Page until the limit is filled, so rows of apps the caller cannot reach do not hide their own.
	var out []store.TerminalRecording
	for offset := 0; len(out) < terminalRecordingListLimit; offset += terminalRecordingListLimit {
		rows, err := rt.terminalRecording.Store().ListTerminalRecordings(r.Context(), terminalRecordingListLimit, offset)
		if err != nil {
			rt.internalError(w, "api: list terminal recordings failed", err)
			return
		}
		full := len(rows) == terminalRecordingListLimit
		out = append(out, slices.DeleteFunc(rows, func(row store.TerminalRecording) bool { return !visible(row) })...)
		if !full {
			break
		}
	}
	rt.writeTerminalRecordings(w, r, out[:min(len(out), terminalRecordingListLimit)])
}

// terminalRecordingVisibility limits the server wide routes to the apps the caller may reach. A restricted
// caller sees only the current incarnation of an existing app: a name alone cannot prove who owned a
// deleted or recreated one.
func (rt *Router) terminalRecordingVisibility(r *http.Request) (func(store.TerminalRecording) bool, error) {
	allowed, filtered, err := rt.callerAppAccess(r, AbilityRoot)
	if err != nil {
		return nil, err
	}
	type current struct {
		exists      bool
		incarnation string
	}
	apps := map[string]current{}
	return func(row store.TerminalRecording) bool {
		if !filtered {
			return true
		}
		if !allowed(row.AppName) {
			return false
		}
		app, seen := apps[row.AppName]
		if !seen {
			svc, err := rt.apps.GetDesiredService(r.Context(), row.AppName)
			if err == nil {
				app = current{exists: true, incarnation: svc.Incarnation}
			} else if !errors.Is(err, store.ErrServiceNotFound) {
				return false
			}
			apps[row.AppName] = app
		}
		return app.exists && app.incarnation == row.Incarnation
	}, nil
}

// handleGetTerminalRecording returns one recording with the output chunks after the given sequence.
func (rt *Router) handleGetTerminalRecording(w http.ResponseWriter, r *http.Request) {
	if !rt.terminalRecordingReady(w) {
		return
	}
	svc, ok := rt.loadExecApp(w, r, r.PathValue("name"))
	if !ok {
		return
	}
	after := -1
	if v := r.URL.Query().Get("after"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < -1 {
			writeError(w, http.StatusBadRequest, "after must be a chunk number")
			return
		}
		after = n
	}
	id := r.PathValue("id")
	row, err := rt.terminalRecording.Store().GetTerminalRecording(r.Context(), id)
	if errors.Is(err, store.ErrTerminalRecordingNotFound) || (err == nil && (row.AppName != svc.Name || row.Incarnation != svc.Incarnation)) {
		writeError(w, http.StatusNotFound, "recording not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: read terminal recording failed", err, slog.String("name", svc.Name))
		return
	}
	setAuditDetail(w, map[string]string{"recording": row.ID, "recorded_actor": row.Actor})
	page, err := rt.terminalRecording.Replay(r.Context(), row, after, terminalRecordingPageSize)
	if errors.Is(err, termrec.ErrNoKey) {
		writeError(w, http.StatusServiceUnavailable, "no master key is loaded, so recordings cannot be opened")
		return
	}
	if err != nil {
		rt.internalError(w, "api: replay terminal recording failed", err, slog.String("name", svc.Name))
		return
	}
	out := terminalRecordingReplayResource{
		Recording: toTerminalRecordingResource(row), Damaged: page.Damaged,
		Chunks: make([]terminalRecordingChunkResource, 0, len(page.Chunks)),
	}
	for _, c := range page.Chunks {
		out.Chunks = append(out.Chunks, terminalRecordingChunkResource{Seq: c.Seq, OffsetMS: c.OffsetMS, Data: c.Data})
	}
	if page.More {
		out.NextAfter = &page.Next
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

// handleDeleteTerminalRecording removes one recording and its stored output.
func (rt *Router) handleDeleteTerminalRecording(w http.ResponseWriter, r *http.Request) {
	if !rt.terminalRecordingReady(w) {
		return
	}
	id := r.PathValue("id")
	setAuditDetail(w, map[string]string{"recording": id})
	visible, err := rt.terminalRecordingVisibility(r)
	if err != nil {
		rt.internalError(w, "api: app access check failed", err)
		return
	}
	row, err := rt.terminalRecording.Store().GetTerminalRecording(r.Context(), id)
	if err == nil && !visible(row) {
		err = store.ErrTerminalRecordingNotFound
	}
	if err == nil {
		err = rt.terminalRecording.Store().DeleteTerminalRecording(r.Context(), id)
	}
	if errors.Is(err, store.ErrTerminalRecordingNotFound) {
		writeError(w, http.StatusNotFound, "recording not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: delete terminal recording failed", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
