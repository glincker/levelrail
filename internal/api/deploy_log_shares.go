package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

const (
	deployLogShareHookPrefix = "/api/v1/hooks/deploy-log-share/"
	deployLogShareTokenLen   = 32
	deployLogShareBodyMax    = 1 << 10

	// AuditActionDeployLogShareCreate is the audit event for handing out an unauthenticated deploy log link.
	AuditActionDeployLogShareCreate = "deploy_log.share.create"
	// AuditActionDeployLogShareView is the audit event for a link being opened, coalesced per window.
	AuditActionDeployLogShareView = "deploy_log.share.view"
	// AuditActionDeployLogShareRevoke is the audit event for withdrawing a link.
	AuditActionDeployLogShareRevoke = "deploy_log.share.revoke"
)

type deployLogShareStore interface {
	CreateDeployLogShare(ctx context.Context, s store.DeployLogShare) error
	ResolveDeployLogShare(ctx context.Context, tokenHash string, now time.Time) (store.DeployLogShare, error)
	ListDeployLogShares(ctx context.Context, app string, now time.Time) ([]store.DeployLogShare, error)
	RevokeDeployLogShare(ctx context.Context, app, id string, now time.Time) (bool, error)
	RecordDeployLogShareView(ctx context.Context, id string, now time.Time, window time.Duration) (bool, error)
}

type deployLogShareResource struct {
	ID           string     `json:"id"`
	DeployID     string     `json:"deploy_id"`
	CreatedBy    string     `json:"created_by"`
	CreatedAt    time.Time  `json:"created_at"`
	ExpiresAt    time.Time  `json:"expires_at"`
	ViewCount    int64      `json:"view_count"`
	LastViewedAt *time.Time `json:"last_viewed_at,omitempty"`
}

type deployLogShareList struct {
	Enabled       bool                     `json:"enabled"`
	MaxTTLSeconds int64                    `json:"max_ttl_seconds"`
	Shares        []deployLogShareResource `json:"shares"`
}

type deployLogShareCreated struct {
	ID        string    `json:"id"`
	Path      string    `json:"path"`
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expires_at"`
}

// deployLogShareViewLimiters keeps one view limiter per router so the capacity can follow the live setting.
var deployLogShareViewLimiters sync.Map

func (rt *Router) deployLogShareViewLimiter() *apiRateLimiter {
	// ref: a840fcb2f503
	if l, ok := deployLogShareViewLimiters.Load(rt); ok {
		return l.(*apiRateLimiter)
	}
	l := newAPIRateLimiter(runtimesettings.ClampLimit(runtimesettings.KeySharingViewRatePerMin, 0))
	l.source = func() int {
		if rt.runtimeSettings == nil {
			return 0
		}
		return rt.runtimeSettings.Limit(context.Background(), runtimesettings.KeySharingViewRatePerMin)
	}
	actual, _ := deployLogShareViewLimiters.LoadOrStore(rt, l)
	return actual.(*apiRateLimiter)
}

func (rt *Router) deployLogSharesEnabled(ctx context.Context) bool {
	return rt.runtimeSettings != nil && rt.runtimeSettings.Bool(ctx, runtimesettings.KeySharingDeployLogs)
}

func (rt *Router) deployLogShareMaxTTL(ctx context.Context) time.Duration {
	if rt.runtimeSettings == nil {
		return 0
	}
	return rt.runtimeSettings.Duration(ctx, runtimesettings.KeySharingMaxTTL)
}

func deployLogShareHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (rt *Router) deployLogShares(w http.ResponseWriter) (deployLogShareStore, bool) {
	st, ok := rt.deployAttempts.(deployLogShareStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "deploy log links are not available")
	}
	return st, ok
}

// deployLogShareCallerIsPerson refuses tokens with no human owner, so an agent or automation token cannot mint public links.
func (rt *Router) deployLogShareCallerIsPerson(w http.ResponseWriter, r *http.Request) bool {
	if _, ok := rt.currentSessionUserID(r); ok {
		return true
	}
	if raw, ok := bearerToken(r); ok {
		if rec, err := rt.lookupBearerToken(r.Context(), raw); err == nil && rec.OwnerUserID != "" {
			if gone, gerr := rt.tokenOwnerGone(r.Context(), rec); gerr == nil && !gone {
				return true
			}
		}
	}
	writeCodedError(w, http.StatusForbidden, errCodeStepUpSessionOnly, "deploy log links must be created by a signed-in person or a token that belongs to one")
	return false
}

// handleCreateDeployLogShare creates a read-only, expiring link to one deploy log of an app.
func (rt *Router) handleCreateDeployLogShare(w http.ResponseWriter, r *http.Request) {
	name, deployID := r.PathValue("name"), r.PathValue("deployId")
	st, ok := rt.deployLogShares(w)
	if !ok {
		return
	}
	if !rt.deployLogSharesEnabled(r.Context()) {
		writeError(w, http.StatusForbidden, "deploy log links are off: turn on the sharing.deploy_logs_enabled setting")
		return
	}
	if !rt.deployLogShareCallerIsPerson(w, r) {
		return
	}
	var req struct {
		TTL string `json:"ttl"`
	}
	if err := decodeJSONBodyLimit(r, &req, deployLogShareBodyMax); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	maxTTL := rt.deployLogShareMaxTTL(r.Context())
	ttl, err := time.ParseDuration(strings.TrimSpace(req.TTL))
	if err != nil || ttl <= 0 {
		writeError(w, http.StatusBadRequest, "ttl must be a positive duration such as 1h")
		return
	}
	if ttl > maxTTL {
		writeError(w, http.StatusBadRequest, "ttl is above the longest allowed link lifetime of "+maxTTL.String())
		return
	}
	svc, ok := rt.loadShareableDeploy(w, r, name, deployID)
	if !ok {
		return
	}
	raw := make([]byte, deployLogShareTokenLen)
	id, idErr := randomTokenID()
	if _, err := rand.Read(raw); err != nil || idErr != nil {
		rt.internalError(w, "api: create deploy log share failed", errors.Join(err, idErr))
		return
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	now := time.Now().UTC()
	expires := now.Add(ttl)
	actor := rt.accessActor(r)
	share := store.DeployLogShare{
		ID: strings.Replace(id, "tok_", "dls_", 1), TokenHash: deployLogShareHash(token),
		AppName: name, AppIncarnation: svc.Incarnation, DeployID: deployID, CreatedBy: actor.name, CreatedAt: now, ExpiresAt: expires,
	}
	if err := st.CreateDeployLogShare(r.Context(), share); err != nil {
		rt.internalError(w, "api: create deploy log share failed", err)
		return
	}
	rt.auditDeployLogShare(r, actor, AuditActionDeployLogShareCreate, share, http.StatusCreated,
		fmt.Sprintf(`{"deploy_id":%q,"expires_at":%q}`, deployID, expires.Format(time.RFC3339)))
	path := deployLogShareHookPrefix + token
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, deployLogShareCreated{ID: share.ID, Path: path, URL: rt.dashboardLink(r.Context(), path), ExpiresAt: expires})
}

// handleListDeployLogShares lists the live deploy log links of an app.
func (rt *Router) handleListDeployLogShares(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	out := deployLogShareList{Enabled: rt.deployLogSharesEnabled(r.Context()), Shares: []deployLogShareResource{}}
	out.MaxTTLSeconds = int64(rt.deployLogShareMaxTTL(r.Context()) / time.Second)
	st, ok := rt.deployAttempts.(deployLogShareStore)
	if !ok {
		out.Enabled = false
	}
	if out.Enabled {
		list, err := st.ListDeployLogShares(r.Context(), name, time.Now().UTC())
		if err != nil {
			rt.internalError(w, "api: list deploy log shares failed", err)
			return
		}
		for _, s := range pageQueryDefault(w, r, list, ctxListMaxLimit(r.Context())) {
			out.Shares = append(out.Shares, deployLogShareResource{ID: s.ID, DeployID: s.DeployID, CreatedBy: s.CreatedBy,
				CreatedAt: s.CreatedAt, ExpiresAt: s.ExpiresAt, ViewCount: s.ViewCount, LastViewedAt: s.LastViewedAt})
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

// handleRevokeDeployLogShare revokes one deploy log link of an app.
func (rt *Router) handleRevokeDeployLogShare(w http.ResponseWriter, r *http.Request) {
	name, id := r.PathValue("name"), r.PathValue("shareId")
	st, ok := rt.deployLogShares(w)
	if !ok {
		return
	}
	found, err := st.RevokeDeployLogShare(r.Context(), name, id, time.Now().UTC())
	if err != nil {
		rt.internalError(w, "api: revoke deploy log share failed", err)
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "share link not found")
		return
	}
	rt.auditDeployLogShare(r, rt.accessActor(r), AuditActionDeployLogShareRevoke, store.DeployLogShare{ID: id, AppName: name}, http.StatusOK, `{}`)
	w.WriteHeader(http.StatusNoContent)
}

// loadShareableDeploy refuses a deploy that does not belong to the app named in the route.
func (rt *Router) loadShareableDeploy(w http.ResponseWriter, r *http.Request, name, deployID string) (*store.DesiredService, bool) {
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if err != nil {
		if errors.Is(err, store.ErrServiceNotFound) {
			writeError(w, http.StatusNotFound, "app not found")
		} else {
			rt.internalError(w, "api: share deploy log: load app failed", err, slog.String("name", name))
		}
		return nil, false
	}
	attempt, err := rt.deployAttempts.GetDeployAttempt(r.Context(), deployID)
	if err != nil && !errors.Is(err, store.ErrDeployAttemptNotFound) {
		rt.internalError(w, "api: share deploy log: load attempt failed", err, slog.String("deploy_id", deployID))
		return nil, false
	}
	if err != nil || attempt.ServiceName != name {
		writeError(w, http.StatusNotFound, "deploy attempt not found")
		return nil, false
	}
	return svc, true
}

type publicDeployLog struct {
	DeployID   string     `json:"deploy_id"`
	Status     string     `json:"status"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	ExpiresAt  time.Time  `json:"expires_at"`
	Log        string     `json:"log"`
}

// handlePublicDeployLogShare returns the masked deploy log behind a share link token.
// Every refusal is the same 404, and the body carries one deploy's masked log only.
func (rt *Router) handlePublicDeployLogShare(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'none'")
	notFound := func() { writeError(w, http.StatusNotFound, "link not found") }
	st, ok := rt.deployAttempts.(deployLogShareStore)
	if !ok || !rt.deployLogSharesEnabled(r.Context()) {
		notFound()
		return
	}
	if ok, retry := rt.deployLogShareViewLimiter().allow("deploy-log-share|" + clientIP(r)); !ok {
		writeRateLimited(w, retry)
		return
	}
	now := time.Now().UTC()
	share, err := st.ResolveDeployLogShare(r.Context(), deployLogShareHash(r.PathValue("token")), now)
	if errors.Is(err, store.ErrDeployLogShareNotFound) {
		notFound()
		return
	}
	if err != nil {
		rt.internalError(w, "api: resolve deploy log share failed", err)
		return
	}
	svc, err := rt.apps.GetDesiredService(r.Context(), share.AppName)
	if err != nil || svc.Incarnation != share.AppIncarnation {
		notFound()
		return
	}
	attempt, err := rt.deployAttempts.GetDeployAttempt(r.Context(), share.DeployID)
	if err != nil || attempt.ServiceName != share.AppName {
		notFound()
		return
	}
	env := secretmask.New()
	for _, v := range svc.Env {
		env.Add(v)
	}
	text, ok := rt.maskedDeployLog(r.Context(), attempt, func(s string) string { return env.Mask(secretmask.Mask(stripLogEscapes(s))) })
	if !ok {
		notFound()
		return
	}
	window := rt.runtimeSettings.Duration(r.Context(), runtimesettings.KeySharingViewAuditWindow)
	first, err := st.RecordDeployLogShareView(context.WithoutCancel(r.Context()), share.ID, now, window)
	if err != nil {
		rt.logger.Warn("api: record deploy log share view failed", slog.String("error", err.Error()))
	}
	if first {
		rt.auditDeployLogShare(r, accessActor{kind: "public", id: share.ID, name: "deploy log link"}, AuditActionDeployLogShareView, share, http.StatusOK, `{}`)
	}
	out := publicDeployLog{DeployID: attempt.ID, Status: attempt.Status, StartedAt: attempt.StartedAt, FinishedAt: attempt.FinishedAt, ExpiresAt: share.ExpiresAt, Log: text}
	if strings.Contains(r.Header.Get("Accept"), "text/html") {
		h.Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprintf(w, "<!doctype html><meta charset=\"utf-8\"><meta name=\"robots\" content=\"noindex\"><title>Deploy log</title><pre>%s</pre>", html.EscapeString(text))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// maskedDeployLog reads the live or persisted log of one attempt and masks each line.
func (rt *Router) maskedDeployLog(ctx context.Context, attempt *store.DeployAttempt, mask func(string) string) (string, bool) {
	var body strings.Builder
	if attempt.FinishedAt == nil {
		if rt.deployRecorder == nil {
			return "", false
		}
		lines, _, unsubscribe, ok := rt.deployRecorder.Snapshot(attempt.ID)
		if ok {
			unsubscribe()
		}
		for _, ev := range lines {
			fmt.Fprintf(&body, "%s %s\n", ev.Stream, mask(ev.Line))
		}
		return body.String(), true
	}
	if rt.deployLogStore == nil {
		return "", false
	}
	entries, err := rt.deployLogStore.QueryDeployLog(ctx, attempt.ID)
	if err != nil {
		rt.logger.Warn("api: deploy log share query failed", slog.String("error", err.Error()))
		return "", false
	}
	for _, e := range rt.mergeTraceIntoLog(ctx, attempt.ID, entries) {
		fmt.Fprintf(&body, "%s %s\n", e.Stream, mask(e.Message))
	}
	return body.String(), true
}

// auditDeployLogShare never records the token or its hash.
func (rt *Router) auditDeployLogShare(r *http.Request, a accessActor, action string, s store.DeployLogShare, status int, detail string) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: deploy log share audit id failed", slog.String("error", err.Error()))
		return
	}
	entry := store.AuditEntry{
		ID: id, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityWriteSensitive, Method: r.Method, Path: "/api/v1/apps/" + s.AppName + "/deploy-log-shares/" + s.ID, StatusCode: status,
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action:     action, Detail: detail,
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: deploy log share audit save failed", slog.String("error", err.Error()), slog.String("share_id", s.ID))
	}
}
