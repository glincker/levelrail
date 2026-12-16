package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	secretShareMaxValueBytes  = 64 << 10
	secretShareBodyLimit      = secretShareMaxValueBytes + 16<<10
	secretShareDefaultHours   = 24
	secretSharePathPrefix     = "/s/"
	envSecretShareReadsPerMin = "APP_SECRET_SHARE_READS_PER_MINUTE"
	defaultSecretShareReads   = 20

	auditActionSecretShareCreated = "secret_share.created"
	auditActionSecretShareRead    = "secret_share.read"
	auditActionSecretShareRevoked = "secret_share.revoked"
	auditActionSecretShareExpired = "secret_share.expired"
)

// secretShareReadLimit is per client address; a guess needs 256 bits so this only blunts floods.
var secretShareReadLimit = sync.OnceValue(func() *apiRateLimiter {
	n := defaultSecretShareReads
	if v, err := strconv.Atoi(os.Getenv(envSecretShareReadsPerMin)); err == nil && v > 0 {
		n = v
	}
	return newAPIRateLimiter(n)
})

type secretShareStore interface {
	CreateSecretShare(ctx context.Context, s store.SecretShare) error
	PeekSecretShare(ctx context.Context, tokenHash string, now time.Time) (time.Time, error)
	ConsumeSecretShare(ctx context.Context, tokenHash string, now time.Time) (store.SecretShare, error)
	ListSecretShares(ctx context.Context, ownerType, ownerID string, now time.Time) ([]store.SecretShare, error)
	RevokeSecretShare(ctx context.Context, ownerType, ownerID, id string) error
	PurgeExpiredSecretShares(ctx context.Context, now time.Time) (int64, error)
}

// secretShareSealer is implemented by secrets.Manager; a control plane with no master key has none.
type secretShareSealer interface {
	SealShare(id, value string) ([]byte, error)
	OpenShare(id string, blob []byte) (string, error)
}

type createSecretShareRequest struct {
	// Value is pasted text; App and Key name an existing app secret instead.
	Value    string       `json:"value,omitempty"`
	App      string       `json:"app,omitempty"`
	Key      string       `json:"key,omitempty"`
	TTLHours int          `json:"ttl_hours,omitempty"`
	StepUp   *stepUpProof `json:"step_up,omitempty"`
}

// secretShareCreated is the only response that ever carries the token.
type secretShareCreated struct {
	ID        string `json:"id"`
	Token     string `json:"token"`
	Path      string `json:"path"`
	ExpiresAt string `json:"expires_at"`
}

type secretShareResource struct {
	ID        string `json:"id"`
	Source    string `json:"source"`
	CreatedAt string `json:"created_at"`
	ExpiresAt string `json:"expires_at"`
}

type secretShareList struct {
	Items         []secretShareResource `json:"items"`
	MaxTTLHours   int                   `json:"max_ttl_hours"`
	DefaultTTLHrs int                   `json:"default_ttl_hours"`
}

type secretSharedValue struct {
	Value string `json:"value"`
}

func hashShareToken(token string) string {
	// ref: 3ca531edc506
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (rt *Router) secretShareMaxHours(ctx context.Context) int {
	if rt.runtimeSettings == nil {
		return 168
	}
	return rt.runtimeSettings.Limit(ctx, runtimesettings.KeySecretShareMaxTTLHours)
}

func (rt *Router) secretShareStore(w http.ResponseWriter) (secretShareStore, secretShareSealer, bool) {
	st, ok := rt.apps.(secretShareStore)
	sealer, sok := rt.secrets.(secretShareSealer)
	if !ok || !sok || rt.secrets == nil {
		writeError(w, http.StatusNotImplemented, "secret shares are not configured on this control plane (no master key set)")
		return nil, nil, false
	}
	return st, sealer, true
}

// purgeSecretShares deletes expired shares and leaves one audit row with the count.
func (rt *Router) purgeSecretShares(ctx context.Context, r *http.Request, st secretShareStore) {
	n, err := st.PurgeExpiredSecretShares(ctx, time.Now())
	if err != nil {
		rt.logger.Warn("api: purge secret shares failed", slog.String("error", err.Error()))
		return
	}
	if n > 0 {
		rt.auditSecretShare(ctx, r, accessActor{kind: "system", id: "system", name: "system"}, auditActionSecretShareExpired, "/api/v1/secret-shares", http.StatusOK, `{"count":`+strconv.FormatInt(n, 10)+`}`)
	}
}

// SweepExpiredSecretShares purges expired shares from a periodic loop, so they go even when nobody creates or lists shares.
func (rt *Router) SweepExpiredSecretShares(ctx context.Context, now time.Time) (int64, error) {
	st, ok := rt.apps.(secretShareStore)
	if !ok {
		return 0, nil
	}
	n, err := st.PurgeExpiredSecretShares(ctx, now)
	if err != nil || n == 0 || rt.auditLog == nil {
		return n, err
	}
	id, idErr := store.NewAuditEntryID()
	if idErr != nil {
		return n, nil
	}
	entry := store.AuditEntry{
		ID: id, ActorType: auditActorSystem, ActorID: "system", ActorName: "system",
		Ability: AbilityWrite, Method: auditMethodEvent, Path: "/api/v1/secret-shares", StatusCode: http.StatusOK,
		CreatedAt: store.FormatAuditTime(now), ClientKind: auditClientKindSystem, Action: auditActionSecretShareExpired,
		Detail: `{"count":` + strconv.FormatInt(n, 10) + `}`,
	}
	if saveErr := rt.auditLog.SaveAuditEntry(ctx, entry); saveErr != nil {
		rt.logger.Warn("api: save secret share sweep audit failed", slog.String("error", saveErr.Error()))
	}
	return n, nil
}

// auditSecretShare writes one audit row. Path and detail never carry the token or the value.
func (rt *Router) auditSecretShare(ctx context.Context, r *http.Request, a accessActor, action, path string, status int, detail string) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: secret share audit id failed", slog.String("error", err.Error()))
		return
	}
	entry := store.AuditEntry{
		ID: id, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityWrite, Method: r.Method, Path: path, StatusCode: status,
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.UserAgent()), Action: action, Detail: detail,
	}
	if err := rt.auditLog.SaveAuditEntry(ctx, entry); err != nil {
		rt.logger.Warn("api: save secret share audit failed", slog.String("action", action), slog.String("error", err.Error()))
	}
}

// handleCreateSecretShare handles POST /api/v1/secret-shares. An app secret needs the same
// access and step-up as revealing it; the value is sealed at once and never logged.
func (rt *Router) handleCreateSecretShare(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	st, sealer, ok := rt.secretShareStore(w)
	if !ok {
		return
	}
	var req createSecretShareRequest
	if !decodeReqLimit(w, r, &req, secretShareBodyLimit) {
		return
	}
	maxHours := rt.secretShareMaxHours(r.Context())
	hours := min(secretShareDefaultHours, maxHours)
	if req.TTLHours != 0 {
		if req.TTLHours < 1 || req.TTLHours > maxHours {
			writeError(w, http.StatusBadRequest, "ttl_hours must be between 1 and "+strconv.Itoa(maxHours))
			return
		}
		hours = req.TTLHours
	}
	owner := rt.accessActor(r)
	if owner.id == "unknown" {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	value, source, ok := rt.secretShareValue(w, r, req)
	if !ok {
		return
	}
	if value == "" || len(value) > secretShareMaxValueBytes {
		writeError(w, http.StatusBadRequest, "the value must be between 1 byte and "+strconv.Itoa(secretShareMaxValueBytes)+" bytes")
		return
	}
	rt.purgeSecretShares(r.Context(), r, st)
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.internalError(w, "api: secret share id failed", err)
		return
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		rt.internalError(w, "api: secret share token failed", err)
		return
	}
	token := base64.RawURLEncoding.EncodeToString(buf)
	sealed, err := sealer.SealShare(id, value)
	if err != nil {
		rt.internalError(w, "api: seal secret share failed", err)
		return
	}
	now := time.Now().UTC()
	exp := now.Add(time.Duration(hours) * time.Hour)
	if err := st.CreateSecretShare(r.Context(), store.SecretShare{
		ID: id, TokenHash: hashShareToken(token), Ciphertext: sealed,
		OwnerType: owner.kind, OwnerID: owner.id, Source: source, CreatedAt: now, ExpiresAt: exp,
	}); err != nil {
		rt.internalError(w, "api: create secret share failed", err)
		return
	}
	rt.auditSecretShare(r.Context(), r, owner, auditActionSecretShareCreated, "/api/v1/secret-shares/"+id, http.StatusCreated, "")
	writeJSON(w, http.StatusCreated, secretShareCreated{ID: id, Token: token, Path: secretSharePathPrefix + token, ExpiresAt: exp.Format(time.RFC3339)})
}

// secretShareValue returns pasted text, or an app secret after the reveal checks. It writes its own refusals.
func (rt *Router) secretShareValue(w http.ResponseWriter, r *http.Request, req createSecretShareRequest) (value, source string, ok bool) {
	if req.App == "" && req.Key == "" {
		return req.Value, "text", true
	}
	if req.Value != "" || req.App == "" || req.Key == "" {
		writeError(w, http.StatusBadRequest, "send either value, or app and key together")
		return "", "", false
	}
	if !rt.requireAppAccess(w, r, req.App, AbilityReadSensitive) {
		return "", "", false
	}
	svc, ok := rt.loadRevealApp(w, r, req.App)
	if !ok {
		return "", "", false
	}
	actor, ok := rt.authorizeReveal(w, r, req.App, stepUpActionReveal, req.StepUp, revealOptions{})
	if !ok {
		return "", "", false
	}
	v, _, ok := rt.resolveRevealValue(w, r, svc, req.Key)
	if !ok {
		return "", "", false
	}
	rt.saveEnvAudit(r.Context(), r, actor, auditActionEnvRevealed, "apps/"+req.App+"/env/"+req.Key, http.StatusOK)
	return v, req.App + "/" + req.Key, true
}

// handleListSecretShares handles GET /api/v1/secret-shares: the caller's own pending shares, metadata only.
func (rt *Router) handleListSecretShares(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	st, _, ok := rt.secretShareStore(w)
	if !ok {
		return
	}
	owner := rt.accessActor(r)
	rt.purgeSecretShares(r.Context(), r, st)
	rows, err := st.ListSecretShares(r.Context(), owner.kind, owner.id, time.Now())
	if err != nil {
		rt.internalError(w, "api: list secret shares failed", err)
		return
	}
	maxHours := rt.secretShareMaxHours(r.Context())
	out := secretShareList{Items: make([]secretShareResource, len(rows)), MaxTTLHours: maxHours, DefaultTTLHrs: min(secretShareDefaultHours, maxHours)}
	for i, s := range rows {
		out.Items[i] = secretShareResource{ID: s.ID, Source: s.Source, CreatedAt: s.CreatedAt.UTC().Format(time.RFC3339), ExpiresAt: s.ExpiresAt.UTC().Format(time.RFC3339)}
	}
	writeJSON(w, http.StatusOK, out)
}

// handleRevokeSecretShare handles DELETE /api/v1/secret-shares/{id}; only the creator may revoke.
func (rt *Router) handleRevokeSecretShare(w http.ResponseWriter, r *http.Request) {
	st, _, ok := rt.secretShareStore(w)
	if !ok {
		return
	}
	owner := rt.accessActor(r)
	id := r.PathValue("id")
	err := st.RevokeSecretShare(r.Context(), owner.kind, owner.id, id)
	if errors.Is(err, store.ErrSecretShareNotFound) {
		writeError(w, http.StatusNotFound, "share not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: revoke secret share failed", err)
		return
	}
	rt.auditSecretShare(r.Context(), r, owner, auditActionSecretShareRevoked, "/api/v1/secret-shares/"+id, http.StatusNoContent, "")
	w.WriteHeader(http.StatusNoContent)
}

// openShareGate applies the shared limits and lookups of the two public share handlers.
// It answers the uniform 404 itself and returns false when the caller must stop.
func (rt *Router) openShareGate(w http.ResponseWriter, r *http.Request) (secretShareStore, secretShareSealer, bool) {
	noStore(w)
	if ok, retry := secretShareReadLimit().allow(clientIP(r)); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
		writeError(w, http.StatusTooManyRequests, "too many requests")
		return nil, nil, false
	}
	st, ok := rt.apps.(secretShareStore)
	sealer, sok := rt.secrets.(secretShareSealer)
	if !ok || !sok || rt.secrets == nil {
		writeError(w, http.StatusNotFound, "not found")
		return nil, nil, false
	}
	return st, sealer, true
}

// handleShareMetadata answers GET /s/{token} with existence and expiry only. Link
// unfurlers and prefetchers use GET, so it must never consume the share.
func (rt *Router) handleShareMetadata(w http.ResponseWriter, r *http.Request) {
	st, _, ok := rt.openShareGate(w, r)
	if !ok {
		return
	}
	expires, err := st.PeekSecretShare(r.Context(), hashShareToken(r.PathValue("token")), time.Now())
	if err != nil {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"exists": true, "expires_at": expires.UTC().Format(time.RFC3339)})
}

// handleOpenSecretShare handles the public POST /s/{token}. Unknown, used, revoked, expired and
// undecryptable links answer the same 404, and the row is deleted in the statement that reads it.
func (rt *Router) handleOpenSecretShare(w http.ResponseWriter, r *http.Request) {
	st, sealer, ok := rt.openShareGate(w, r)
	if !ok {
		return
	}
	share, err := st.ConsumeSecretShare(r.Context(), hashShareToken(r.PathValue("token")), time.Now())
	if errors.Is(err, store.ErrSecretShareNotFound) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: open secret share failed", err)
		return
	}
	rt.auditSecretShare(r.Context(), r, accessActor{kind: "anonymous", id: "anonymous", name: "link holder"}, auditActionSecretShareRead, "/api/v1/secret-shares/"+share.ID, http.StatusOK, "")
	value, err := sealer.OpenShare(share.ID, share.Ciphertext)
	if err != nil {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	writeJSON(w, http.StatusOK, secretSharedValue{Value: value})
}
