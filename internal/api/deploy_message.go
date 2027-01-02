package api

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

const (
	deployMessageDropped = "the deploy message was not recorded: no deploy record exists yet. Add it as a note on the deploy once it appears"
	deployMessageUnsaved = "the deploy message could not be saved, add it as a note on the deploy"
)

type deployMessageKey struct{}

type deployMessage struct{ text, by string }

// withDeployMessage validates a trigger's message like a deploy note and carries it to the attempt
// the request creates. false means the refusal was already written.
func (rt *Router) withDeployMessage(w http.ResponseWriter, r *http.Request, message string) (*http.Request, bool) {
	// ref: e29e968d65f9
	if strings.TrimSpace(message) == "" {
		return r, true
	}
	if _, ok := rt.deployAttempts.(deployNoteStore); !ok {
		writeError(w, http.StatusNotImplemented, "deploy messages are not configured on this control plane")
		return r, false
	}
	text, err := validateResourceDescription(message, rt.runtimeSettings.Limit(r.Context(), runtimesettings.KeyResourceDescriptionMaxChars))
	if err != nil {
		writeError(w, http.StatusBadRequest, "message: "+strings.TrimPrefix(err.Error(), "description "))
		return r, false
	}
	return r.WithContext(context.WithValue(r.Context(), deployMessageKey{}, deployMessage{text: text, by: rt.eventActor(r)})), true
}

// recordDeployMessage saves the carried message as the attempt's note, returning a warning when it was not kept.
func (rt *Router) recordDeployMessage(ctx context.Context, app, attemptID string) string {
	m, ok := ctx.Value(deployMessageKey{}).(deployMessage)
	if !ok {
		return ""
	}
	s, ok := rt.deployAttempts.(deployNoteStore)
	if !ok || attemptID == "" {
		return deployMessageDropped
	}
	if err := s.SetDeployNote(context.WithoutCancel(ctx), app, attemptID, m.text, m.by); err != nil {
		rt.logger.Warn("api: save deploy message failed", slog.String("attempt_id", attemptID), slog.String("error", err.Error()))
		return deployMessageUnsaved
	}
	return ""
}

// deployWarning adds a lost deploy message to the warning a trigger already carries.
func (rt *Router) deployWarning(ctx context.Context, app, attemptID, warning string) string {
	return joinWarnings(warning, rt.recordDeployMessage(ctx, app, attemptID))
}

func joinWarnings(a, b string) string {
	return strings.Trim(a+"; "+b, "; ")
}
