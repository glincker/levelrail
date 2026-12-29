package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/envrules"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

const (
	secretRequestPathPrefix   = "/secret-request/"
	secretRequestDefaultHours = 24
	secretRequestMaxFields    = 20
	secretRequestMaxNote      = 500
	secretRequestRuleKind     = "secret_request_fulfilled"

	auditActionSecretRequestCreated   = "secret_request.created"
	auditActionSecretRequestFulfilled = "secret_request.fulfilled"
	auditActionSecretRequestRevoked   = "secret_request.revoked"
)

type secretRequestStore interface {
	CreateSecretRequest(ctx context.Context, s store.SecretRequest) error
	PeekSecretRequest(ctx context.Context, tokenHash string, now time.Time) (store.SecretRequest, error)
	ClaimSecretRequest(ctx context.Context, tokenHash string, now time.Time) (store.SecretRequest, error)
	ReleaseSecretRequest(ctx context.Context, id string) error
	ListSecretRequests(ctx context.Context, app string, now time.Time) ([]store.SecretRequest, error)
	RevokeSecretRequest(ctx context.Context, app, id string) error
	PurgeSecretRequests(ctx context.Context, now time.Time) error
}

type createSecretRequestRequest struct {
	Fields   []string `json:"fields"`
	Note     string   `json:"note,omitempty"`
	TTLHours int      `json:"ttl_hours,omitempty"`
}

// secretRequestCreated is the only response that ever carries the token.
type secretRequestCreated struct {
	ID        string `json:"id"`
	Path      string `json:"path"`
	ExpiresAt string `json:"expires_at"`
}

type secretRequestResource struct {
	ID          string   `json:"id"`
	Fields      []string `json:"fields"`
	Note        string   `json:"note,omitempty"`
	RequestedBy string   `json:"requested_by"`
	CreatedAt   string   `json:"created_at"`
	ExpiresAt   string   `json:"expires_at"`
}

type secretRequestList struct {
	Items       []secretRequestResource `json:"items"`
	MaxTTLHours int                     `json:"max_ttl_hours"`
}

// secretRequestInfo is what the link holder sees: no stored value, nothing about other keys.
type secretRequestInfo struct {
	App         string   `json:"app"`
	Fields      []string `json:"fields"`
	Note        string   `json:"note,omitempty"`
	RequestedBy string   `json:"requested_by"`
	ExpiresAt   string   `json:"expires_at"`
}

type fulfillSecretRequest struct {
	Values map[string]string `json:"values"`
}

func (rt *Router) secretRequestMaxHours(ctx context.Context) int {
	// ref: 3dd6a1463097
	if rt.runtimeSettings == nil {
		return 168
	}
	return rt.runtimeSettings.Limit(ctx, runtimesettings.KeySecretRequestMaxTTLHours)
}

func (rt *Router) secretRequestStore(w http.ResponseWriter) (secretRequestStore, bool) {
	st, ok := rt.apps.(secretRequestStore)
	if !ok || rt.secrets == nil {
		writeError(w, http.StatusNotImplemented, "secrets are not configured on this control plane (no master key set)")
		return nil, false
	}
	return st, true
}

// checkSecretRequestKeys applies the gates a direct secret write applies to these names.
func (rt *Router) checkSecretRequestKeys(w http.ResponseWriter, r *http.Request, app *store.DesiredService, keys []string) bool {
	probe := make(map[string]string, len(keys))
	for _, k := range keys {
		probe[k] = "value"
	}
	if _, ok := rt.checkEnvWrite(r.Context(), w, probe, existingEnv(app), envrules.Options{Secret: true}); !ok {
		return false
	}
	if rt.refuseBindMountRun(w, r, app.BindMounts, slices.ContainsFunc(keys, envrules.RunsCode)) {
		return false
	}
	if !rt.enforceSecretPolicy(r.Context(), w, app.EnvironmentID, keys) || rt.refuseModelOwned(w, r, app.Name, slices.Clone(keys)...) {
		return false
	}
	if err := secrets.AppNamespace(app.Name); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return false
	}
	stored, err := rt.secrets.ListKeys(r.Context(), app.Name)
	if err != nil {
		rt.internalError(w, "api: secret request: list keys failed", err, slog.String("name", app.Name))
		return false
	}
	for _, s := range stored {
		if s.Locked && slices.Contains(keys, s.Key) {
			writeError(w, http.StatusConflict, s.Key+" is locked, unlock it before asking for a new value")
			return false
		}
	}
	return true
}

// handleCreateSecretRequest handles POST /api/v1/apps/{name}/secret-requests.
func (rt *Router) handleCreateSecretRequest(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	st, ok := rt.secretRequestStore(w)
	if !ok {
		return
	}
	name := r.PathValue("name")
	if refuseReservedApp(w, name) || rt.refuseIfProtected(w, r, name) {
		return
	}
	var req createSecretRequestRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if len(req.Fields) == 0 || len(req.Fields) > secretRequestMaxFields {
		writeError(w, http.StatusBadRequest, "name between 1 and "+strconv.Itoa(secretRequestMaxFields)+" fields")
		return
	}
	fields := slices.Clone(req.Fields)
	slices.Sort(fields)
	fields = slices.Compact(fields)
	note := strings.TrimSpace(req.Note)
	if len(note) > secretRequestMaxNote {
		writeError(w, http.StatusBadRequest, "the note is too long")
		return
	}
	maxHours := rt.secretRequestMaxHours(r.Context())
	hours := min(secretRequestDefaultHours, maxHours)
	if req.TTLHours != 0 {
		if req.TTLHours < 1 || req.TTLHours > maxHours {
			writeError(w, http.StatusBadRequest, "ttl_hours must be between 1 and "+strconv.Itoa(maxHours))
			return
		}
		hours = req.TTLHours
	}
	app, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: secret request: load app failed", err, slog.String("name", name))
		return
	}
	if !rt.checkSecretRequestKeys(w, r, app, fields) {
		return
	}
	if err := st.PurgeSecretRequests(r.Context(), time.Now()); err != nil {
		rt.logger.Warn("api: purge secret requests failed", slog.String("error", err.Error()))
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.internalError(w, "api: secret request id failed", err)
		return
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		rt.internalError(w, "api: secret request token failed", err)
		return
	}
	token := base64.RawURLEncoding.EncodeToString(buf)
	actor := rt.accessActor(r)
	now := time.Now().UTC()
	exp := now.Add(time.Duration(hours) * time.Hour)
	if err := st.CreateSecretRequest(r.Context(), store.SecretRequest{
		ID: id, TokenHash: hashShareToken(token), App: name, Fields: fields, Note: note,
		OwnerType: actor.kind, OwnerID: actor.id, OwnerName: actor.name, CreatedAt: now, ExpiresAt: exp,
	}); err != nil {
		rt.internalError(w, "api: create secret request failed", err)
		return
	}
	rt.auditSecretShare(r.Context(), r, actor, auditActionSecretRequestCreated, "/api/v1/apps/"+name+"/secret-requests/"+id, http.StatusCreated, "")
	writeJSON(w, http.StatusCreated, secretRequestCreated{ID: id, Path: secretRequestPathPrefix + token, ExpiresAt: exp.Format(time.RFC3339)})
}

// handleListSecretRequests lists open secret requests.
// handleListSecretRequests handles GET /api/v1/apps/{name}/secret-requests: open requests, never links.
func (rt *Router) handleListSecretRequests(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.secretRequestStore(w)
	if !ok {
		return
	}
	rows, err := st.ListSecretRequests(r.Context(), r.PathValue("name"), time.Now())
	if err != nil {
		rt.internalError(w, "api: list secret requests failed", err)
		return
	}
	out := secretRequestList{Items: make([]secretRequestResource, len(rows)), MaxTTLHours: rt.secretRequestMaxHours(r.Context())}
	for i, s := range rows {
		out.Items[i] = secretRequestResource{
			ID: s.ID, Fields: s.Fields, Note: s.Note, RequestedBy: s.OwnerName,
			CreatedAt: s.CreatedAt.Format(time.RFC3339), ExpiresAt: s.ExpiresAt.Format(time.RFC3339),
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// handleRevokeSecretRequest revokes an open secret request.
// handleRevokeSecretRequest handles DELETE /api/v1/apps/{name}/secret-requests/{id}.
func (rt *Router) handleRevokeSecretRequest(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.secretRequestStore(w)
	if !ok {
		return
	}
	name, id := r.PathValue("name"), r.PathValue("id")
	err := st.RevokeSecretRequest(r.Context(), name, id)
	if errors.Is(err, store.ErrSecretRequestNotFound) {
		writeError(w, http.StatusNotFound, "request not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: revoke secret request failed", err)
		return
	}
	rt.auditSecretShare(r.Context(), r, rt.accessActor(r), auditActionSecretRequestRevoked, "/api/v1/apps/"+name+"/secret-requests/"+id, http.StatusNoContent, "")
	w.WriteHeader(http.StatusNoContent)
}

// secretRequestGate applies the limits shared with one-time shares to both public handlers.
func (rt *Router) secretRequestGate(w http.ResponseWriter, r *http.Request) (secretRequestStore, bool) {
	noStore(w)
	if ok, retry := secretShareReadLimit().allow(clientIP(r)); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
		writeError(w, http.StatusTooManyRequests, "too many requests")
		return nil, false
	}
	st, ok := rt.apps.(secretRequestStore)
	if !ok || rt.secrets == nil {
		writeError(w, http.StatusNotFound, "not found")
		return nil, false
	}
	return st, true
}

// handleSecretRequestInfo handles GET /public/secret-requests/{token}.
func (rt *Router) handleSecretRequestInfo(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.secretRequestGate(w, r)
	if !ok {
		return
	}
	s, err := st.PeekSecretRequest(r.Context(), hashShareToken(r.PathValue("token")), time.Now())
	if err != nil || !rt.secretRequesterMayWrite(r.Context(), s) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	writeJSON(w, http.StatusOK, secretRequestInfo{App: s.App, Fields: s.Fields, Note: s.Note, RequestedBy: s.OwnerName, ExpiresAt: s.ExpiresAt.Format(time.RFC3339)})
}

// secretRequesterMayWrite rechecks whoever sent the link, so it dies with their access. Unknown is no.
func (rt *Router) secretRequesterMayWrite(ctx context.Context, s store.SecretRequest) bool {
	kind := store.PrincipalTypeUser
	if s.OwnerType == "token" {
		kind = store.PrincipalTypeToken
	}
	who := store.AppAutoPromote{EnabledByType: kind, EnabledByID: s.OwnerID, AppName: s.App}
	ctx = withAgentRoute(ctx, "POST /api/v1/apps/{name}/secret-requests")
	abilities, _, ok, err := rt.principalAbilities(ctx, who, true)
	if err == nil && ok {
		var policies []store.Policy
		if policies, err = rt.principalPolicies(ctx, kind, s.OwnerID); err == nil {
			c := &refCaller{principalType: kind, principalID: s.OwnerID, abilities: abilities, policies: policies}
			ok, err = rt.refAllowed(ctx, c, AbilityWriteSensitive, appRef(s.App))
		}
	}
	if err == nil && ok && slices.ContainsFunc(s.Fields, envrules.RunsCode) {
		var mounts []store.ServiceBindMount
		if mounts, err = rt.bindMountsOf(ctx, s.App); err == nil {
			var msg string
			msg, err = rt.bindMountRequesterRefusal(ctx, mounts, s.App, kind, s.OwnerID)
			ok = msg == ""
		}
	}
	if err != nil {
		rt.logger.Warn("api: secret request: recheck requester failed, link refused", slog.String("error", err.Error()), slog.String("name", s.App))
		return false
	}
	return ok
}

// secretRequestValueRefusal checks the sent values without reading anything about the app's other keys.
func (rt *Router) secretRequestValueRefusal(ctx context.Context, fields []string, values map[string]string) string {
	if len(values) != len(fields) {
		return "send a value for every field and nothing else"
	}
	for _, k := range fields {
		v := values[k]
		if v == "" || len(v) > secretShareMaxValueBytes {
			return "send a value for every field"
		}
		// A provider reference would read a vault with the app's rights, which a link holder has no claim to.
		if rt.resolvesThroughProvider(ctx, v) {
			return k + " must be the value itself, not a provider reference"
		}
	}
	return rt.envRefusal(ctx, values, envrules.Existing{}, envrules.Options{Secret: true, Multiline: true})
}

// handleFulfillSecretRequest accepts the values for a secret request.
// handleFulfillSecretRequest handles POST /public/secret-requests/{token}. Values go straight
// into the app's secrets and are never logged, echoed or shown to the requester.
func (rt *Router) handleFulfillSecretRequest(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.secretRequestGate(w, r)
	if !ok {
		return
	}
	hash := hashShareToken(r.PathValue("token"))
	peek, err := st.PeekSecretRequest(r.Context(), hash, time.Now())
	if err != nil || !rt.secretRequesterMayWrite(r.Context(), peek) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	var req fulfillSecretRequest
	if !decodeReqLimit(w, r, &req, secretRequestMaxFields*secretShareMaxValueBytes) {
		return
	}
	if msg := rt.secretRequestValueRefusal(r.Context(), peek.Fields, req.Values); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	release := lockAppName(peek.App)
	defer release()
	app, err := rt.apps.GetDesiredService(r.Context(), peek.App)
	if err != nil || rt.appLockError(r.Context(), peek.App) != nil {
		writeError(w, http.StatusConflict, "this app cannot take new values right now, ask the person who sent the link")
		return
	}
	claimed, err := st.ClaimSecretRequest(r.Context(), hash, time.Now())
	if errors.Is(err, store.ErrSecretRequestNotFound) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: claim secret request failed", err)
		return
	}
	if err := rt.saveRequestedSecrets(r.Context(), app, claimed.Fields, req.Values); err != nil {
		if rerr := st.ReleaseSecretRequest(context.WithoutCancel(r.Context()), claimed.ID); rerr != nil {
			rt.logger.Error("api: release secret request failed", slog.String("error", rerr.Error()))
		}
		rt.logger.Error("api: save requested secrets failed", slog.String("error", err.Error()), slog.String("name", claimed.App))
		writeError(w, http.StatusConflict, "the values could not be saved, ask the person who sent the link")
		return
	}
	// Sending mail must not hold up writes to the app.
	release()
	rt.secretRequestDone(r, claimed)
	w.WriteHeader(http.StatusNoContent)
}

// saveRequestedSecrets stores, declares and drops plain copies, the same order PUT secrets uses.
func (rt *Router) saveRequestedSecrets(ctx context.Context, app *store.DesiredService, keys []string, values map[string]string) error {
	if err := secrets.AppNamespace(app.Name); err != nil {
		return err
	}
	if mode, _ := rt.secretPolicyMode(ctx, app.EnvironmentID); mode == runtimesettings.SecretRefModeEnforce {
		return errors.New("environment now requires secret references")
	}
	owned, err := rt.modelOwnedEnv(ctx, app.Name)
	if err != nil {
		return fmt.Errorf("check model env names: %w", err)
	}
	for _, k := range keys {
		if owned[k] {
			return fmt.Errorf("%s belongs to an attached model", k)
		}
		if err := rt.secrets.SetValueGuarded(ctx, app.Name, k, values[k], false); err != nil {
			return fmt.Errorf("set %s: %w", k, err)
		}
		if _, err := rt.declareSecretEnv(ctx, app.Name, k, true); err != nil {
			return err
		}
		if err := rt.forgetComposeVariables(ctx, *app, k); err != nil {
			return fmt.Errorf("remove older plain copies of %s: %w", k, err)
		}
		if _, plain := app.Env[k]; plain {
			remover, ok := rt.apps.(plainEnvKeyRemover)
			if !ok {
				return fmt.Errorf("%s exists as a plain variable and cannot be converted", k)
			}
			if _, err := remover.RemoveServicePlainEnvKey(ctx, app.Name, k); err != nil {
				return fmt.Errorf("remove plain copy of %s: %w", k, err)
			}
		}
	}
	return nil
}

// secretRequestDone audits, adds the timeline event and tells the requester through the alert inbox.
func (rt *Router) secretRequestDone(r *http.Request, s store.SecretRequest) {
	ctx := context.WithoutCancel(r.Context())
	rt.auditSecretShare(ctx, r, accessActor{kind: "anonymous", id: "anonymous", name: "link holder"}, auditActionSecretRequestFulfilled,
		"/api/v1/apps/"+s.App+"/secret-requests/"+s.ID, http.StatusNoContent, "")
	title := keysTitle("Secrets received from a request link", s.Fields)
	rt.recordAppEvent(r, store.AppEvent{AppName: s.App, Kind: store.AppEventSecretChange, Keys: s.Fields, Title: title})
	if h, ok := rt.inbox.(dnsWatchHistory); ok {
		if err := h.RecordHistory(ctx, alerting.HistoryEntry{
			RuleID: secretRequestRuleKind, RuleName: "Secret request answered", RuleKind: secretRequestRuleKind,
			ResourceID: "secret_request:" + s.ID, App: s.App, Severity: alerting.SeverityInfo,
			Event: alerting.EventResolved, Outcome: alerting.OutcomeSent,
			Detail: title + " (asked by " + s.OwnerName + ").",
		}); err != nil {
			rt.logger.Warn("api: secret request inbox entry failed", slog.String("error", err.Error()))
		}
	}
	rt.notifySecretRequester(ctx, s, title)
	rt.nudgeReconciler()
}
