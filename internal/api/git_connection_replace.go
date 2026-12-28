package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/glincker/levelrail/internal/store"
)

// gitReplaceResource is the connection after a replacement, plus the apps that use it. It carries no token.
type gitReplaceResource struct {
	gitConnectionResource
	Sources []string `json:"sources"`
}

const errGitReplaceOAuth = "this connection was authorized in the browser and has no pasted token to replace; use Re-authorize"

// replaceGitConnectionToken serves replace_connection_id on POST /api/v1/git-connections:
// it checks a new access token against the connection's own host and saves it on the
// same connection, so app sources keep working. Any refusal leaves the old token in place.
func (rt *Router) replaceGitConnectionToken(w http.ResponseWriter, r *http.Request, req createGitConnectionRequest) {
	// ref: 173cdf1df212
	ctx := r.Context()
	token := strings.TrimSpace(req.Token)
	if token == "" {
		writeError(w, http.StatusBadRequest, "token is required")
		return
	}
	if strings.ContainsFunc(token, func(c rune) bool { return unicode.IsSpace(c) || unicode.IsControl(c) }) {
		writeError(w, http.StatusBadRequest, "the token must be a single value without spaces or line breaks")
		return
	}
	c, err := rt.gitConns.GetGitConnection(ctx, strings.TrimSpace(req.ReplaceConnectionID))
	if errors.Is(err, store.ErrGitConnectionNotFound) {
		writeError(w, http.StatusNotFound, "no such git connection")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get git connection failed", err)
		return
	}
	adapter, ok := rt.gitAdapter(c.Provider)
	if !ok || adapter.publicClient || c.ClientID != "" || rt.gitSecret(ctx, c.SecretsKey, gitConnRefreshTokenKey) != "" {
		writeError(w, http.StatusConflict, errGitReplaceOAuth)
		return
	}
	if msg := gitReplaceTargetMismatch(c, req); msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	if c.AccountID == "" {
		writeError(w, http.StatusConflict, "the account of this connection is not known, so the new token cannot be matched to it; add the token as a new connection")
		return
	}
	acct, scopes, refusal := rt.verifyGitPAT(ctx, adapter, c, token)
	if refusal != nil {
		writeError(w, refusal.status, refusal.msg)
		return
	}
	if acct.ID != c.AccountID {
		writeError(w, http.StatusConflict, fmt.Sprintf("the token belongs to %s, but this connection is for %s; create the token as %s, or add it as a new connection", acct.Login, c.AccountName, c.AccountName))
		return
	}
	// Once the save starts, a dropped request must not leave it half done.
	sctx := context.WithoutCancel(ctx)
	if err := rt.saveReplacedGitToken(sctx, c, acct, scopes, token); err != nil {
		switch {
		case errors.Is(err, store.ErrGitConnectionNotFound):
			writeError(w, http.StatusNotFound, "this connection was disconnected while the token was checked; nothing was saved")
		case errors.Is(err, errGitReplaceChanged):
			writeError(w, http.StatusConflict, "this connection changed while the token was checked; nothing was saved, try again")
		default:
			rt.internalError(w, "api: replace git connection token failed", err, slog.String("connection", c.ID))
		}
		return
	}
	rt.auditGitConn(sctx, r, "git_connection.token_replaced", c.ID)
	rt.logger.Info("api: git token replaced", slog.String("connection", c.ID), slog.String("provider", c.Provider))
	updated, err := rt.gitConns.GetGitConnection(sctx, c.ID)
	if err != nil {
		rt.internalError(w, "api: reload git connection failed", err, slog.String("connection", c.ID))
		return
	}
	sources, err := rt.gitConns.ListGitSourcesByConnection(sctx, c.ID)
	if err != nil {
		rt.internalError(w, "api: list sources of git connection failed", err, slog.String("connection", c.ID))
		return
	}
	if sources == nil {
		sources = []string{}
	}
	writeJSON(w, http.StatusOK, gitReplaceResource{gitConnectionResource: rt.gitConnectionResourceFor(sctx, updated), Sources: sources})
}

// gitReplaceTargetMismatch refuses a provider or instance URL, when the caller sent one, that is not the connection's own.
func gitReplaceTargetMismatch(c store.GitConnection, req createGitConnectionRequest) string {
	provider, instance := strings.TrimSpace(req.Provider), strings.TrimSpace(req.InstanceURL)
	if provider != "" {
		var msg string
		if provider, instance, msg = applyForgePreset(provider, instance); msg != "" {
			return msg
		}
		if provider != c.Provider {
			return "this connection is for " + c.Provider + ", not " + provider
		}
	}
	if instance != "" && !onConnectionHost(instance, c) {
		return "this connection is for " + c.Host + "; a token of another host needs its own connection"
	}
	return ""
}

var errGitReplaceChanged = errors.New("api: git connection changed during the token check")

// saveReplacedGitToken stores a verified token under the connection's lock, the
// one rotation and refresh take, and clears what described the old token.
func (rt *Router) saveReplacedGitToken(ctx context.Context, checked store.GitConnection, acct gitAccountInfo, scopes, token string) error {
	unlock := rt.gitOAuthLocks.lock(checked.ID)
	defer unlock()
	c, err := rt.gitConns.GetGitConnection(ctx, checked.ID)
	if err != nil {
		return err
	}
	if c.AccountID != checked.AccountID || c.InstanceURL != checked.InstanceURL || c.ClientID != checked.ClientID {
		return errGitReplaceChanged
	}
	oldExpiry := rt.gitSecret(ctx, c.SecretsKey, gitConnCredExpiresKey)
	useUntil := strconv.FormatInt(time.Now().AddDate(bitbucketServerTokenExpiryYears, 0, 0).Unix(), 10)
	if err := rt.gitConnSecrets.SetValue(ctx, c.SecretsKey, gitConnTokenExpiresKey, useUntil); err != nil {
		return fmt.Errorf("save token use limit: %w", err)
	}
	if err := rt.saveRotatedGitToken(ctx, c, token, time.Time{}); err != nil {
		// The old token is still stored, so it keeps its own expiry.
		rt.setGitSecret(ctx, c.SecretsKey, gitConnCredExpiresKey, oldExpiry)
		return fmt.Errorf("save token: %w", err)
	}
	if _, err := rt.gitConns.GetGitConnection(ctx, c.ID); errors.Is(err, store.ErrGitConnectionNotFound) {
		// Disconnect does not take the lock: never leave a token behind for a deleted connection.
		if derr := rt.gitConnSecrets.DeleteAll(ctx, c.SecretsKey); derr != nil {
			return fmt.Errorf("remove token of a disconnected connection: %w", derr)
		}
		return err
	}
	if err := rt.gitConns.SetGitConnectionAccount(ctx, c.ID, acct.ID, acct.Login, scopes); err != nil {
		rt.logger.Warn("api: record git connection account failed", slog.String("connection", c.ID), slog.String("error", err.Error()))
	}
	rt.learnGitExpiry(ctx, c)
	gitPendingTokens.Delete(gitPendingKey{rt: rt, id: c.ID})
	rt.markGitConnOK(ctx, c.ID)
	rt.clearGitExpiryNotice(ctx, c.ID)
	gitAccessCacheMu.Lock()
	delete(gitAccessCache, c.ID)
	gitAccessCacheMu.Unlock()
	rt.invalidateGitRepoCache(ctx, gitRepoCacheKey(c.Provider, c.ID))
	rt.syncLentRegistryTokens(ctx, c.ID, token)
	return nil
}
