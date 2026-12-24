package api

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/glincker/levelrail/internal/envredact"
)

const (
	maxVariableNoteChars = 280
	maxVariableNotes     = 500
	maxVariableKeyBytes  = 256
	variableNoteBody     = 8 << 10
)

type variableNoteStore interface {
	ListVariableNotes(ctx context.Context, app string) (map[string]string, error)
	SaveVariableNote(ctx context.Context, app, key, note string) error
	CopyVariableNotes(ctx context.Context, from, to string) error
}

type variableNotesResource struct {
	Notes map[string]string `json:"notes"`
}

type variableNoteRequest struct {
	Note string `json:"note"`
}

type variableNoteResource struct {
	Key  string `json:"key"`
	Note string `json:"note"`
}

// handleListEnvNotes lists the short note on each variable, never a value.
func (rt *Router) handleListEnvNotes(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.apps.(variableNoteStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "variable notes are not available on this control plane")
		return
	}
	name := r.PathValue("name")
	if _, ok := rt.loadRevealApp(w, r, name); !ok {
		return
	}
	notes, err := st.ListVariableNotes(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: list variable notes failed", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, variableNotesResource{Notes: notes})
}

// handlePutEnvNote sets the short note on one variable; an empty note removes it.
func (rt *Router) handlePutEnvNote(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.apps.(variableNoteStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "variable notes are not available on this control plane")
		return
	}
	name, key := r.PathValue("name"), r.PathValue("key")
	if rt.refuseIfProtected(w, r, name) {
		return
	}
	if key == "" || len(key) > maxVariableKeyBytes || strings.ContainsAny(key, "=\x00") {
		writeError(w, http.StatusBadRequest, "env keys must be non-empty, at most 256 bytes and contain no = or NUL")
		return
	}
	var req variableNoteRequest
	if !decodeReqLimit(w, r, &req, variableNoteBody) {
		return
	}
	// One line, so a note cannot break up the CLI table.
	note := strings.Join(strings.Fields(req.Note), " ")
	if utf8.RuneCountInString(note) > maxVariableNoteChars {
		writeError(w, http.StatusBadRequest, "a note can be at most 280 characters")
		return
	}
	svc, ok := rt.loadRevealApp(w, r, name)
	if !ok {
		return
	}
	if note != "" {
		if rt.noteHoldsValue(r.Context(), name, key, svc.Env[key], note) {
			writeError(w, http.StatusBadRequest, "the note contains this variable's hidden value; anyone who can see the app can read notes, so describe where to get it instead")
			return
		}
		notes, err := st.ListVariableNotes(r.Context(), name)
		if err != nil {
			rt.internalError(w, "api: list variable notes failed", err, slog.String("name", name))
			return
		}
		if _, had := notes[key]; !had && len(notes) >= maxVariableNotes {
			writeError(w, http.StatusBadRequest, "this app has too many variable notes, remove some first")
			return
		}
	}
	if err := st.SaveVariableNote(r.Context(), name, key, note); err != nil {
		rt.internalError(w, "api: save variable note failed", err, slog.String("name", name), slog.String("key", key))
		return
	}
	writeJSON(w, http.StatusOK, variableNoteResource{Key: key, Note: note})
}

// noteHoldsValue reports a masked plain value pasted into its own note. Unreadable settings count as masked.
func (rt *Router) noteHoldsValue(ctx context.Context, name, key, value, note string) bool {
	if value == "" || !strings.Contains(note, value) {
		return false
	}
	s, ok := rt.envSettingsFor(ctx, name)
	if !ok {
		return true
	}
	shown, _ := envredact.Value(key, value, s.SensitiveOverrides)
	return shown == envredact.Placeholder
}

// copyVariableNotes gives a clone its source's notes; a failure never fails the clone.
func (rt *Router) copyVariableNotes(ctx context.Context, from, to string) {
	st, ok := rt.apps.(variableNoteStore)
	if !ok {
		return
	}
	if err := st.CopyVariableNotes(ctx, from, to); err != nil {
		rt.logger.Error("api: copy variable notes failed", slog.String("error", err.Error()), slog.String("name", from), slog.String("clone", to))
	}
}
