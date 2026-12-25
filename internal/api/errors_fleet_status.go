package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

// Outcomes of one item of a status change.
const (
	errorMoveDone      = "done"
	errorMoveWould     = "would"
	errorMoveUnchanged = "unchanged"
	errorMoveChanged   = "changed"
	errorMoveGone      = "gone"
	errorMoveDenied    = "denied"
	errorMoveFailed    = "failed"
)

type errorStatusItem struct {
	App         string `json:"app"`
	Fingerprint string `json:"fingerprint"`
	// Seen is the status the caller saw; the change is skipped when it no longer holds.
	Seen string `json:"seen"`
	// To overrides the request's status, used to undo.
	To string `json:"to,omitempty"`
}

type errorStatusRequest struct {
	Status string            `json:"status,omitempty"`
	DryRun bool              `json:"dry_run,omitempty"`
	Items  []errorStatusItem `json:"items"`
}

type errorStatusResult struct {
	App         string `json:"app"`
	Fingerprint string `json:"fingerprint"`
	Title       string `json:"title,omitempty"`
	// From is the status found, To the one asked for.
	From  string `json:"from,omitempty"`
	To    string `json:"to"`
	State string `json:"state"`
}

type errorStatusResponse struct {
	DryRun  bool                `json:"dry_run"`
	Results []errorStatusResult `json:"results"`
	// Undo puts changed items back when sent as items of the same route.
	Undo []errorStatusItem `json:"undo"`
}

func validErrorStatus(s string) bool {
	// ref: 33d4d9134289
	return s == telemetry.ErrorStatusOpen || s == telemetry.ErrorStatusResolved || s == telemetry.ErrorStatusIgnored
}

func parseErrorStatusRequest(req errorStatusRequest, maxItems int) ([]errorStatusItem, string) {
	if len(req.Items) == 0 {
		return nil, "items must list at least one error"
	}
	if len(req.Items) > maxItems {
		return nil, fmt.Sprintf("at most %d errors can be changed at once", maxItems)
	}
	seen := map[string]bool{}
	out := make([]errorStatusItem, 0, len(req.Items))
	for _, it := range req.Items {
		if it.To == "" {
			it.To = req.Status
		}
		if it.App == "" || it.Fingerprint == "" || !validErrorStatus(it.Seen) || !validErrorStatus(it.To) {
			return nil, "every item needs app, fingerprint, a seen status and a new status (open, resolved or ignored)"
		}
		if key := it.App + "/" + it.Fingerprint; !seen[key] {
			seen[key] = true
			out = append(out, it)
		}
	}
	return out, ""
}

// handleSetFleetErrorStatus resolves, ignores or reopens errors of several apps at once.
func (rt *Router) handleSetFleetErrorStatus(w http.ResponseWriter, r *http.Request) {
	// The path names no app, so the agent gates cannot judge it.
	rec, err := rt.callerTokenRecord(r)
	if err != nil {
		rt.internalError(w, "api: error status: resolve token", err)
		return
	}
	if agentNameFrom(r.Context()) != "" || (rec != nil && rec.AgentName != "") {
		writeError(w, http.StatusForbidden, "agent tokens cannot change errors of several apps, change them on each app")
		return
	}
	st, ok := rt.fleetErrorStoreOr501(w)
	if !ok {
		return
	}
	var req errorStatusRequest
	if err := decodeJSONBodyLimit(r, &req, 1<<20); err != nil {
		writeError(w, http.StatusBadRequest, errBadBody)
		return
	}
	items, msg := parseErrorStatusRequest(req, rt.errorFleetLimit(r.Context(), runtimesettings.KeyErrorsFleetStatusMaxItems))
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	canRead, _, err := rt.callerAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: error status: app visibility", err)
		return
	}
	writable := map[string]bool{}
	mayWrite := func(app string) (bool, error) {
		if v, ok := writable[app]; ok {
			return v, nil
		}
		denied, err := rt.firstDeniedRef(r, AbilityWriteSensitive, []resourceRef{appRef(app)})
		if err != nil {
			return false, err
		}
		writable[app] = denied == nil
		return denied == nil, nil
	}
	// An audit row must name who did it, so an unresolved caller changes nothing.
	actorType, actorID, actorName, err := rt.errorStatusActor(r, rec)
	if err != nil {
		rt.internalError(w, "api: error status: resolve caller", err)
		return
	}
	out := errorStatusResponse{DryRun: req.DryRun, Results: make([]errorStatusResult, 0, len(items)), Undo: []errorStatusItem{}}
	for _, it := range items {
		res := errorStatusResult{App: it.App, Fingerprint: it.Fingerprint, To: it.To}
		if err := rt.moveErrorStatus(r.Context(), st, it, req.DryRun, canRead, mayWrite, &res); err != nil {
			rt.logger.Error("api: error status: change failed", slog.String("name", it.App), slog.String("error", err.Error()))
			res.State = errorMoveFailed
		}
		out.Results = append(out.Results, res)
		if res.State != errorMoveDone {
			continue
		}
		out.Undo = append(out.Undo, errorStatusItem{App: it.App, Fingerprint: it.Fingerprint, Seen: it.To, To: it.Seen})
		// One audit row per changed error, pathed like the single error route.
		sr := r.Clone(r.Context())
		sr.Method = http.MethodPatch
		sr.URL.Path = "/api/v1/apps/" + it.App + "/errors/" + it.Fingerprint
		rt.recordAudit(r.Context(), sr, AbilityWriteSensitive, actorType, actorID, actorName, http.StatusOK)
	}
	if len(out.Undo) > 0 {
		rt.errTrack.causes.drop()
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) errorStatusActor(r *http.Request, rec *store.APIToken) (actorType, actorID, actorName string, err error) {
	principalType, principalID, _, err := rt.callerPrincipal(r)
	if err != nil {
		return "", "", "", err
	}
	if principalID == "" {
		return "", "", "", errors.New("api: caller has no id")
	}
	actorType, tokenName := "session", principalID
	if principalType == store.PrincipalTypeToken {
		actorType = "token"
		if rec != nil && rec.Name != "" {
			tokenName = rec.Name
		}
	}
	return actorType, principalID, rt.auditActorName(r.Context(), actorType, principalID, tokenName), nil
}

// moveErrorStatus fills res for one item. An unreadable app answers like a missing error.
func (rt *Router) moveErrorStatus(ctx context.Context, st fleetErrorStore, it errorStatusItem, dryRun bool,
	canRead func(string) bool, mayWrite func(string) (bool, error), res *errorStatusResult) error {
	if !canRead(it.App) {
		res.State = errorMoveGone
		return nil
	}
	title, status, err := st.GetErrorIssueHead(ctx, errorResourcePrefix+it.App, it.Fingerprint)
	if errors.Is(err, telemetry.ErrNoErrorIssue) {
		res.State = errorMoveGone
		return nil
	}
	if err != nil {
		return err
	}
	res.Title, res.From = title, status
	ok, err := mayWrite(it.App)
	if err != nil {
		return err
	}
	switch {
	case !ok:
		res.State = errorMoveDenied
	case status != it.Seen:
		res.State = errorMoveChanged
	case it.Seen == it.To:
		res.State = errorMoveUnchanged
	case dryRun:
		res.State = errorMoveWould
	default:
		current, moved, err := st.MoveErrorIssueStatus(ctx, errorResourcePrefix+it.App, it.Fingerprint, it.Seen, it.To)
		switch {
		case errors.Is(err, telemetry.ErrNoErrorIssue):
			res.State = errorMoveGone
		case err != nil:
			return err
		case moved:
			res.State = errorMoveDone
		default:
			res.From, res.State = current, errorMoveChanged
		}
	}
	return nil
}
