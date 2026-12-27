package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

type composeRevisionResource struct {
	Revision   int      `json:"revision"`
	Source     string   `json:"source"`
	TemplateID string   `json:"template_id,omitempty"`
	Profiles   []string `json:"profiles,omitempty"`
	CreatedBy  string   `json:"created_by,omitempty"`
	CreatedAt  string   `json:"created_at"`
	Compose    string   `json:"compose,omitempty"`
}

func toComposeRevisionResource(rev store.ComposeRevision, withBody bool) composeRevisionResource {
	out := composeRevisionResource{
		Revision: rev.Revision, Source: rev.Source, TemplateID: rev.TemplateID, Profiles: rev.Profiles,
		CreatedBy: rev.CreatedBy, CreatedAt: rev.CreatedAt.UTC().Format(time.RFC3339),
	}
	if withBody {
		out.Compose = rev.Compose
	}
	return out
}

// composeRevisionHistoryLimit bounds the history list, newest first.
const composeRevisionHistoryLimit = 50

// handleListComposeRevisions handles GET /api/v1/apps/{name}/compose/revisions.
func (rt *Router) handleListComposeRevisions(w http.ResponseWriter, r *http.Request) {
	revs := rt.composeRevisionStore()
	if revs == nil {
		writeError(w, http.StatusNotImplemented, "compose history is not available on this store")
		return
	}
	appID := r.PathValue("name")
	list, err := revs.ListComposeRevisions(r.Context(), appID, composeRevisionHistoryLimit)
	if err != nil {
		rt.internalError(w, "api: compose: list revisions failed", err, slog.String("app", appID))
		return
	}
	out := make([]composeRevisionResource, 0, len(list))
	for _, rev := range list {
		out = append(out, toComposeRevisionResource(rev, false))
	}
	writeJSON(w, http.StatusOK, map[string]any{"app_id": appID, "revisions": out})
}

// handleGetComposeRevision handles GET /api/v1/apps/{name}/compose/revisions/{revision}.
func (rt *Router) handleGetComposeRevision(w http.ResponseWriter, r *http.Request) {
	revs := rt.composeRevisionStore()
	if revs == nil {
		writeError(w, http.StatusNotImplemented, "compose history is not available on this store")
		return
	}
	n, err := strconv.Atoi(r.PathValue("revision"))
	if err != nil || n <= 0 {
		writeError(w, http.StatusBadRequest, "revision must be a positive integer")
		return
	}
	appID := r.PathValue("name")
	rev, err := revs.GetComposeRevision(r.Context(), appID, n)
	if errors.Is(err, store.ErrComposeRevisionNotFound) {
		writeError(w, http.StatusNotFound, "compose revision not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: compose: get revision failed", err, slog.String("app", appID))
		return
	}
	writeJSON(w, http.StatusOK, toComposeRevisionResource(rev, true))
}

// composeVariablesNamespace holds each revision's ${VAR} values as secrets, so they never sit beside the file.
func composeVariablesNamespace(appID string) string {
	return secrets.ControlPlaneService("compose-variables/" + appID)
}

const composeVariablesKeyPrefix = "rev_"

func composeVariablesKey(revision int) string {
	return composeVariablesKeyPrefix + strconv.Itoa(revision)
}

// saveComposeVariables is best effort like the revision itself: without a master key a rollback asks for the values again.
func (rt *Router) saveComposeVariables(ctx context.Context, appID string, revision int, vars map[string]string) {
	if len(vars) == 0 || revision == 0 {
		return
	}
	if rt.secrets == nil {
		rt.logger.Warn("api: compose: variables not kept for rollback, secrets are not configured", slog.String("app", appID), slog.Int("revision", revision))
		return
	}
	raw, err := json.Marshal(vars)
	if err == nil {
		err = rt.secrets.SetValueGuarded(ctx, composeVariablesNamespace(appID), composeVariablesKey(revision), string(raw), true)
	}
	if err != nil {
		rt.logger.Error("api: compose: keep revision variables failed", slog.String("app", appID), slog.Int("revision", revision), slog.String("error", err.Error()))
	}
}

// loadComposeVariables returns the values saved with a revision, nil when it had none.
func (rt *Router) loadComposeVariables(ctx context.Context, appID string, revision int) (map[string]string, error) {
	if rt.secrets == nil {
		return nil, nil
	}
	raw, err := rt.secrets.Resolve(ctx, composeVariablesNamespace(appID), composeVariablesKey(revision))
	if errors.Is(err, secrets.ErrValueNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load compose variables: %w", err)
	}
	var vars map[string]string
	if json.Unmarshal([]byte(raw), &vars) != nil {
		// The decoder's error can quote the value, so it is dropped.
		return nil, errors.New("load compose variables: stored value is not readable")
	}
	return vars, nil
}

// dropComposeVariables runs when a stack is gone or starts over, so a later owner of the name cannot roll back into old values.
func (rt *Router) dropComposeVariables(ctx context.Context, appID string) error {
	if rt.secrets == nil {
		return nil
	}
	if err := rt.secrets.DeleteAll(ctx, composeVariablesNamespace(appID)); err != nil {
		return fmt.Errorf("drop compose variables: %w", err)
	}
	return nil
}

type composeRollbackRequest struct {
	Revision int `json:"revision,omitempty"`
}

// handleRollbackCompose handles POST /api/v1/apps/{name}/compose/rollback:
// re-applies an earlier compose file (default: the one before the latest)
// through the normal deploy path, recorded as a new revision.
func (rt *Router) handleRollbackCompose(w http.ResponseWriter, r *http.Request) {
	revs := rt.composeRevisionStore()
	if revs == nil {
		writeError(w, http.StatusNotImplemented, "compose history is not available on this store")
		return
	}
	var req composeRollbackRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	appID := r.PathValue("name")
	// deployComposeBody holds a rollback in a protected environment for approval.
	if _, ok := rt.freezeGate(w, r, appID, freezeOverride{}); !ok {
		return
	}
	latest, err := revs.GetComposeRevision(r.Context(), appID, 0)
	if errors.Is(err, store.ErrComposeRevisionNotFound) {
		writeError(w, http.StatusNotFound, "this app has no compose history to roll back to")
		return
	}
	if err != nil {
		rt.internalError(w, "api: compose: rollback: load latest failed", err, slog.String("app", appID))
		return
	}
	target := req.Revision
	if target == 0 {
		target = latest.Revision - 1
	}
	if target <= 0 || target == latest.Revision {
		writeError(w, http.StatusConflict, "no earlier compose revision to roll back to")
		return
	}
	rev, err := revs.GetComposeRevision(r.Context(), appID, target)
	if errors.Is(err, store.ErrComposeRevisionNotFound) {
		writeError(w, http.StatusNotFound, "compose revision not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: compose: rollback: load target failed", err, slog.String("app", appID))
		return
	}
	mu := composeGitLock(appID)
	mu.Lock()
	defer mu.Unlock()
	grants, ok := rt.rollbackCapGrants(w, r, appID, rev.TemplateID)
	if !ok {
		return
	}
	members, err := rt.appGroups.ListServicesByApp(r.Context(), appID)
	if err != nil {
		rt.internalError(w, "api: compose: rollback: list services failed", err, slog.String("app", appID))
		return
	}
	var variables map[string]string
	// With no service left the name may have a new owner, who must not get the old values.
	if len(members) > 0 {
		variables, err = rt.loadComposeVariables(r.Context(), appID, rev.Revision)
	}
	if err != nil {
		rt.internalError(w, "api: compose: rollback: load variables failed", err, slog.String("app", appID))
		return
	}
	var added []string
	resp, ok := rt.deployComposeBody(w, r, appID, []byte(rev.Compose), composeDeployOpts{
		profiles: rev.Profiles, source: store.ComposeRevisionSourceRollback, templateID: rev.TemplateID, variables: variables,
		capGrants: grants, dropUngrantedCaps: rev.TemplateID != "", addedCaps: &added,
	})
	if !ok {
		return
	}
	rt.auditAddedCapabilities(r, appID, rev.TemplateID, "compose_rollback", added)
	rt.logger.Info("api: compose: rolled back", slog.String("app", appID), slog.Int("from", latest.Revision), slog.Int("to", target), slog.Int("revision", resp.Revision))
	writeJSON(w, http.StatusOK, map[string]any{"app_id": appID, "rolled_back_to": target, "deploy": resp})
}
