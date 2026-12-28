package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

// deployNoteStore is the optional deployAttempts capability behind deploy notes.
type deployNoteStore interface {
	SetDeployNote(ctx context.Context, serviceName, attemptID, note, by string) error
	DeployNotes(ctx context.Context, attemptIDs []string) (map[string]string, error)
}

type deployNoteBody struct {
	Note string `json:"note"`
}

// deployNotes returns notes by attempt id; a failure reads as no notes for display.
func (rt *Router) deployNotes(ctx context.Context, ids ...string) map[string]string {
	// ref: 5acac8ea52e3
	s, ok := rt.deployAttempts.(deployNoteStore)
	if !ok {
		return nil
	}
	notes, err := s.DeployNotes(ctx, ids)
	if err != nil {
		rt.logger.Warn("api: list deploy notes failed", slog.String("error", err.Error()))
		return nil
	}
	return notes
}

// handlePutDeployNote handles PUT /api/v1/apps/{name}/deploys/{deployId}/note; an empty note clears it.
func (rt *Router) handlePutDeployNote(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.deployAttempts.(deployNoteStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "deploy notes are not configured on this control plane")
		return
	}
	a, ok := rt.loadAppAttempt(w, r)
	if !ok {
		return
	}
	maxChars := rt.runtimeSettings.Limit(r.Context(), runtimesettings.KeyResourceDescriptionMaxChars)
	var body deployNoteBody
	// JSON escaping can grow a character to twelve bytes (a surrogate pair).
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, int64(maxChars)*12+4096)).Decode(&body); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
			return
		}
		writeError(w, http.StatusBadRequest, "body must be {\"note\": \"...\"}")
		return
	}
	note, err := validateResourceDescription(body.Note, maxChars)
	if err != nil {
		writeError(w, http.StatusBadRequest, "note: "+strings.TrimPrefix(err.Error(), "description "))
		return
	}
	if err := s.SetDeployNote(r.Context(), a.ServiceName, a.ID, note, rt.eventActor(r)); err != nil {
		rt.internalError(w, "api: set deploy note failed", err, slog.String("attempt_id", a.ID))
		return
	}
	rt.writeAttempt(w, r, a.ID)
}
