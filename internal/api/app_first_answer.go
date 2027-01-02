package api

import (
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/catalog"
	"github.com/glincker/levelrail/internal/deploysmoke"
	"github.com/glincker/levelrail/internal/firstanswer"
	"github.com/glincker/levelrail/internal/store"
)

// firstAnswerAttempt bounds one request's work; the caller polls.
const firstAnswerAttempt = 5 * time.Second

// firstAnswerAccess is the template's login page, only for the service that serves it.
func firstAnswerAccess(svc *store.DesiredService) *catalog.Access {
	// ref: 86d0d36b56c3
	tpl, ok := catalog.TemplateByID(svc.TemplateID)
	if !ok {
		return nil
	}
	access := catalog.AccessFor(tpl)
	if access == nil || svc.Name != svc.AppID+"-"+access.Service {
		return nil
	}
	return access
}

// handleGetAppFirstAnswer handles GET /api/v1/apps/{name}/first-answer: asks
// the app's login page once. The answer's body is never returned or stored.
func (rt *Router) handleGetAppFirstAnswer(w http.ResponseWriter, r *http.Request) {
	var since time.Time
	if raw := r.URL.Query().Get("since"); raw != "" {
		var err error
		if since, err = time.Parse(time.RFC3339, raw); err != nil {
			writeError(w, http.StatusBadRequest, "since must be an RFC 3339 time")
			return
		}
	}
	if rt.execRuntime == nil {
		writeError(w, http.StatusNotImplemented, "this control plane cannot reach apps")
		return
	}
	svc, ok := rt.loadAppForGate(w, r)
	if !ok {
		return
	}
	checker := firstanswer.Checker{Asker: &deploysmoke.Runner{Runtime: rt.execRuntime, Paths: rt.meshPaths, LocalNodeID: rt.localNodeID}}
	// A timeout no longer than the interval means exactly one attempt.
	res := checker.Wait(r.Context(), *svc, firstAnswerAccess(svc), since, firstanswer.Options{
		Timeout: firstAnswerAttempt, Interval: firstAnswerAttempt, AttemptTimeout: firstAnswerAttempt,
	})
	if since.IsZero() {
		res.TookMs = 0
	}
	writeJSON(w, http.StatusOK, res)
}
