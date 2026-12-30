package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/iac"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	timeMachinePageDefault = 50
	timeMachinePageMax     = 200
	timeMachineLabelMax    = 200
)

type snapshotResource struct {
	ID       int64           `json:"id"`
	At       string          `json:"at"`
	Label    string          `json:"label"`
	Pinned   bool            `json:"pinned"`
	Causes   json.RawMessage `json:"causes"`
	Counts   json.RawMessage `json:"counts"`
	Changes  json.RawMessage `json:"changes"`
	Warnings json.RawMessage `json:"warnings"`
}

type snapshotDetail struct {
	snapshotResource
	Files []iac.ExportFile `json:"files"`
}

type snapshotListResponse struct {
	Enabled    bool               `json:"enabled"`
	KeepDays   int                `json:"keep_days"`
	Items      []snapshotResource `json:"items"`
	NextBefore int64              `json:"next_before"`
	LastError  *snapshotFailure   `json:"last_error,omitempty"`
}

type snapshotDiffResponse struct {
	From     int64              `json:"from"`
	To       any                `json:"to"`
	Items    []iac.ResourceDiff `json:"items"`
	Warnings []string           `json:"warnings"`
}

func jsonOr(raw, empty string) json.RawMessage {
	// ref: b5aec38a1789
	if raw == "" || raw == "null" || !json.Valid([]byte(raw)) {
		return json.RawMessage(empty)
	}
	return json.RawMessage(raw)
}

func toSnapshotResource(s store.ServerSnapshot) snapshotResource {
	return snapshotResource{
		ID: s.ID, At: s.At.UTC().Format(time.RFC3339), Label: s.Label, Pinned: s.Pinned,
		Causes: jsonOr(s.Causes, "[]"), Counts: jsonOr(s.Counts, "{}"), Changes: jsonOr(s.Changes, `{"items":[]}`), Warnings: jsonOr(s.Warnings, "[]"),
	}
}

func (rt *Router) snapshotStoreOr501(w http.ResponseWriter) (timeMachineStore, bool) {
	if ts := rt.snapshots(); ts != nil {
		return ts, true
	}
	writeError(w, http.StatusNotImplemented, "the time machine is not available on this server")
	return nil, false
}

// snapshotByID writes the response itself when ok is false.
func (rt *Router) snapshotByID(w http.ResponseWriter, r *http.Request, raw string) (store.ServerSnapshot, bool) {
	var row store.ServerSnapshot
	ts, ok := rt.snapshotStoreOr501(w)
	if !ok {
		return row, false
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "the point id must be a positive number")
		return row, false
	}
	row, err = ts.GetServerSnapshot(r.Context(), id)
	switch {
	case errors.Is(err, store.ErrServerSnapshotNotFound):
		writeError(w, http.StatusNotFound, "no such point in the time machine")
	case err != nil:
		rt.internalError(w, "api: time machine: read point failed", err)
	}
	return row, err == nil
}

func (rt *Router) handleTimeMachineList(w http.ResponseWriter, r *http.Request) {
	ts, ok := rt.snapshotStoreOr501(w)
	if !ok {
		return
	}
	q := r.URL.Query()
	limit, before := timeMachinePageDefault, int64(0)
	var until time.Time
	var err error
	if v := q.Get("limit"); v != "" {
		if limit, err = strconv.Atoi(v); err != nil || limit <= 0 {
			writeError(w, http.StatusBadRequest, "limit must be a positive number")
			return
		}
	}
	limit = min(limit, timeMachinePageMax)
	if v := q.Get("before"); v != "" {
		if before, err = strconv.ParseInt(v, 10, 64); err != nil || before <= 0 {
			writeError(w, http.StatusBadRequest, "before must be a point id")
			return
		}
	}
	if v := q.Get("at"); v != "" {
		if until, err = time.Parse(time.RFC3339, v); err != nil {
			writeError(w, http.StatusBadRequest, "at must be an RFC 3339 time")
			return
		}
		limit = 1
	}
	rows, err := ts.ListServerSnapshots(r.Context(), before, until, limit+1)
	if err != nil {
		rt.internalError(w, "api: time machine: list failed", err)
		return
	}
	out := snapshotListResponse{
		Enabled: rt.timeMachineEnabled(r.Context()), KeepDays: rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyTimeMachineKeepDays),
		Items: []snapshotResource{}, LastError: rt.timeMachine.lastFailure(),
	}
	if len(rows) > limit {
		rows = rows[:limit]
		if until.IsZero() {
			out.NextBefore = rows[len(rows)-1].ID
		}
	}
	for _, row := range rows {
		out.Items = append(out.Items, toSnapshotResource(row))
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) handleTimeMachineGet(w http.ResponseWriter, r *http.Request) {
	row, ok := rt.snapshotByID(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	files, _, err := snapshotFiles(row)
	if err != nil {
		rt.internalError(w, "api: time machine: read point failed", err)
		return
	}
	writeJSON(w, http.StatusOK, snapshotDetail{snapshotResource: toSnapshotResource(row), Files: files})
}

func (rt *Router) handleTimeMachineDiff(w http.ResponseWriter, r *http.Request) {
	row, ok := rt.snapshotByID(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	from, fromSkip, err := snapshotFiles(row)
	if err != nil {
		rt.internalError(w, "api: time machine: read point failed", err)
		return
	}
	out := snapshotDiffResponse{From: row.ID, To: "now", Warnings: []string{}}
	var to []iac.ExportFile
	var toSkip []iac.Kind
	recorded := pointWarnings(row)
	if target := r.URL.Query().Get("to"); target != "" && target != "now" {
		other, ok := rt.snapshotByID(w, r, target)
		if !ok {
			return
		}
		out.To = other.ID
		recorded = append(recorded, pointWarnings(other)...)
		if to, toSkip, err = snapshotFiles(other); err != nil {
			rt.internalError(w, "api: time machine: read point failed", err)
			return
		}
	} else {
		cur, err := rt.readServerState(r.Context())
		if err != nil {
			rt.internalError(w, "api: time machine: read current state failed", err)
			return
		}
		to, toSkip = cur.files, cur.unreadable
		recorded = append(recorded, cur.warnings...)
	}
	skip := kindSet(fromSkip, toSkip)
	if out.Items, err = iac.DiffFiles(from, to, skip); err != nil {
		rt.internalError(w, "api: time machine: compare failed", err)
		return
	}
	refs, err := iac.SnapshotRefs(append(slices.Clone(from), to...))
	if err != nil {
		rt.internalError(w, "api: time machine: compare failed", err)
		return
	}
	for _, k := range iac.Kinds {
		// A feature that is off and holds nothing is not worth a warning on every diff.
		used := slices.ContainsFunc(refs, func(x iac.ResourceRef) bool { return x.Kind == k })
		if skip[k] && (used || slices.Contains(recorded, couldNotRead(k))) {
			out.Warnings = append(out.Warnings, string(k)+" is not compared: it could not be read at one of the two moments")
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func pointWarnings(row store.ServerSnapshot) []string {
	var out []string
	if json.Unmarshal([]byte(row.Warnings), &out) != nil {
		return nil
	}
	return out
}

// timeMachineLabel writes the refusal itself when ok is false.
func timeMachineLabel(w http.ResponseWriter, label string) (string, bool) {
	label = strings.TrimSpace(label)
	if len(label) > timeMachineLabelMax {
		writeError(w, http.StatusBadRequest, "label is at most "+strconv.Itoa(timeMachineLabelMax)+" characters")
		return "", false
	}
	return label, true
}

// timeMachineRequester names the caller of a manual capture.
func (rt *Router) timeMachineRequester(r *http.Request) snapshotCause {
	actorType := store.PrincipalTypeToken
	if _, ok := rt.currentSessionUserID(r); ok {
		actorType = auditActorSession
	}
	return snapshotCause{
		Actor:  timeMachineActor(actorType, rt.appCommandActor(r)),
		Method: r.Method, Path: auditRequestPath(r.URL.Path), Count: 1,
	}
}

func (rt *Router) handleTimeMachineSave(w http.ResponseWriter, r *http.Request) {
	if _, ok := rt.snapshotStoreOr501(w); !ok {
		return
	}
	var body struct {
		Label string `json:"label"`
	}
	if !decodeReq(w, r, &body) {
		return
	}
	label, ok := timeMachineLabel(w, body.Label)
	if !ok {
		return
	}
	row, err := rt.takeSnapshot(r.Context(), snapshotRequest{label: label, pinned: true, force: true, causes: []snapshotCause{rt.timeMachineRequester(r)}})
	if err != nil {
		rt.internalError(w, "api: time machine: capture failed", err)
		return
	}
	writeJSON(w, http.StatusCreated, toSnapshotResource(row))
}

func (rt *Router) handleTimeMachinePatch(w http.ResponseWriter, r *http.Request) {
	row, ok := rt.snapshotByID(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	var body struct {
		Label  *string `json:"label"`
		Pinned *bool   `json:"pinned"`
	}
	if !decodeReq(w, r, &body) {
		return
	}
	if body.Label != nil {
		label, ok := timeMachineLabel(w, *body.Label)
		if !ok {
			return
		}
		body.Label, row.Label = &label, label
	}
	if body.Pinned != nil {
		row.Pinned = *body.Pinned
	}
	if err := rt.snapshots().UpdateServerSnapshot(r.Context(), row.ID, body.Label, body.Pinned); err != nil {
		rt.internalError(w, "api: time machine: update failed", err)
		return
	}
	writeJSON(w, http.StatusOK, toSnapshotResource(row))
}
