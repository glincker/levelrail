package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/hubs"
	"github.com/glincker/levelrail/internal/store"
)

const errCodeTokenNarrower = "token_narrower"

type tokenNarrowerBody struct {
	Error string   `json:"error"`
	Code  string   `json:"code"`
	Lost  []string `json:"lost"`
}

// writeTokenNarrower answers 409 with the lost rights so a client can ask before retrying.
func writeTokenNarrower(w http.ResponseWriter, err error) {
	// ref: 367842258ec8
	var ne *hubs.NarrowerError
	lost := []string{}
	if errors.As(err, &ne) {
		lost = ne.Lost
	}
	writeJSON(w, http.StatusConflict, tokenNarrowerBody{Error: err.Error(), Code: errCodeTokenNarrower, Lost: lost})
}

// auditHubRotate records a token replacement apart from a first connect, with no token in the detail.
func (rt *Router) auditHubRotate(r *http.Request, hub string, allowNarrower bool, rotErr error) {
	if rt.auditLog == nil {
		return
	}
	ctx := context.WithoutCancel(r.Context())
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: hub rotate audit id failed", slog.String("error", err.Error()))
		return
	}
	typ, actorID, name, _ := rt.currentActor(r)
	if typ == store.PrincipalTypeUser {
		typ = auditActorSession
	}
	action := hub + ".token.rotate"
	result, status := "ok", http.StatusOK
	if rotErr != nil {
		result, status = "stored_with_error", http.StatusInternalServerError
	}
	detail, _ := json.Marshal(map[string]any{"hub": hub, "result": result, "allow_narrower": allowNarrower})
	entry := store.AuditEntry{
		ID: id, ActorType: typ, ActorID: actorID, ActorName: name, Ability: AbilityRoot, Method: r.Method,
		Path: auditRequestPath(r.URL.Path), StatusCode: status, RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")), Action: action, Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(ctx, entry); err != nil {
		rt.logger.Warn("api: hub rotate audit failed", slog.String("action", action), slog.String("error", err.Error()))
	}
}
