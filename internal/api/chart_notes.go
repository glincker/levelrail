package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const maxListedChartNotes = 500

// chartNoteStore is the optional apps store capability behind chart notes.
type chartNoteStore interface {
	AddChartNote(ctx context.Context, n store.ChartNote, maxPerApp int) (store.ChartNote, error)
	ListChartNotes(ctx context.Context, app string, limit int) ([]store.ChartNote, error)
	DeleteChartNote(ctx context.Context, app, id string) error
}

type chartNoteResource struct {
	ID        string    `json:"id"`
	At        time.Time `json:"at"`
	Text      string    `json:"text"`
	Author    string    `json:"author"`
	CreatedAt time.Time `json:"created_at"`
}

type chartNotesResource struct {
	MaxChars int                 `json:"max_chars"`
	Notes    []chartNoteResource `json:"notes"`
}

type createChartNoteRequest struct {
	Text string     `json:"text"`
	At   *time.Time `json:"at,omitempty"`
}

func toChartNoteResource(n store.ChartNote) chartNoteResource {
	// ref: fb5edae6c736
	return chartNoteResource{ID: n.ID, At: n.At, Text: n.Text, Author: n.Author, CreatedAt: n.CreatedAt}
}

func (rt *Router) chartNoteTarget(w http.ResponseWriter, r *http.Request) (chartNoteStore, string, bool) {
	s, ok := rt.apps.(chartNoteStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "chart notes are not available on this control plane")
		return nil, "", false
	}
	name := r.PathValue("name")
	if _, ok := rt.loadRevealApp(w, r, name); !ok {
		return nil, "", false
	}
	return s, name, true
}

func (rt *Router) chartNoteMaxChars(ctx context.Context) int {
	return rt.runtimeSettings.Limit(ctx, runtimesettings.KeyResourceDescriptionMaxChars)
}

// handleListChartNotes handles GET /api/v1/apps/{name}/chart-notes, newest marked time first.
func (rt *Router) handleListChartNotes(w http.ResponseWriter, r *http.Request) {
	s, name, ok := rt.chartNoteTarget(w, r)
	if !ok {
		return
	}
	notes, err := s.ListChartNotes(r.Context(), name, maxListedChartNotes)
	if err != nil {
		rt.internalError(w, "api: list chart notes failed", err, slog.String("name", name))
		return
	}
	res := chartNotesResource{MaxChars: rt.chartNoteMaxChars(r.Context()), Notes: make([]chartNoteResource, 0, len(notes))}
	for _, n := range notes {
		res.Notes = append(res.Notes, toChartNoteResource(n))
	}
	writeJSON(w, http.StatusOK, res)
}

// handleCreateChartNote handles POST /api/v1/apps/{name}/chart-notes; without "at" the note marks now.
func (rt *Router) handleCreateChartNote(w http.ResponseWriter, r *http.Request) {
	s, name, ok := rt.chartNoteTarget(w, r)
	if !ok {
		return
	}
	maxChars := rt.chartNoteMaxChars(r.Context())
	// JSON escaping can grow a character to twelve bytes (a surrogate pair).
	req, ok := decodeJSON[createChartNoteRequest](w, r, int64(maxChars)*12+4096, decodeTooLarge(), decodeMessage("body must be {\"text\": \"...\", \"at\": \"RFC 3339, optional\"}"))
	if !ok {
		return
	}
	text, err := validateResourceDescription(req.Text, maxChars)
	if err != nil {
		writeError(w, http.StatusBadRequest, "text: "+strings.TrimPrefix(err.Error(), "description "))
		return
	}
	if text == "" {
		writeError(w, http.StatusBadRequest, "text is required")
		return
	}
	at := time.Now()
	if req.At != nil {
		at = *req.At
	}
	days := rt.runtimeSettings.Limit(r.Context(), runtimesettings.KeyChartNoteMaxOffsetDays)
	if now := time.Now(); at.Before(now.AddDate(0, 0, -days)) || at.After(now.AddDate(0, 0, days)) {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("at must be within %d days of now", days))
		return
	}
	maxNotes := rt.runtimeSettings.Limit(r.Context(), runtimesettings.KeyChartNotesMaxPerApp)
	n, err := s.AddChartNote(r.Context(), store.ChartNote{AppName: name, At: at, Text: text, Author: rt.eventActor(r)}, maxNotes)
	if errors.Is(err, store.ErrChartNoteLimit) {
		writeError(w, http.StatusConflict, fmt.Sprintf("this app already has %d chart notes: delete one first", maxNotes))
		return
	}
	if err != nil {
		rt.internalError(w, "api: add chart note failed", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusCreated, toChartNoteResource(n))
}

// handleDeleteChartNote handles DELETE /api/v1/apps/{name}/chart-notes/{noteId}.
func (rt *Router) handleDeleteChartNote(w http.ResponseWriter, r *http.Request) {
	s, name, ok := rt.chartNoteTarget(w, r)
	if !ok {
		return
	}
	err := s.DeleteChartNote(r.Context(), name, r.PathValue("noteId"))
	if errors.Is(err, store.ErrChartNoteNotFound) {
		writeError(w, http.StatusNotFound, "chart note not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: delete chart note failed", err, slog.String("name", name))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
