package api

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/proxyrepo"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/safego"
	"github.com/glincker/levelrail/internal/webhook"
)

const (
	auditProxyRepoWebhookRotate = "proxy_repo.webhook_secret_rotated"
	proxyRepoWebhookSecretKey   = "webhook_secret"
)

func proxyRepoSecretsKey(id string) string { return "proxy-repo/" + id }

func (rt *Router) handleRotateProxyRepoWebhookSecret(w http.ResponseWriter, r *http.Request) {
	// ref: e9f17db7758b
	_, repo, ok := rt.proxyRepoTarget(w, r)
	if !ok {
		return
	}
	if rt.gitSourceSecrets == nil {
		writeError(w, http.StatusNotImplemented, "webhook secrets need a master key on this control plane")
		return
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		rt.internalError(w, "api: proxy webhook secret: random failed", err)
		return
	}
	secret := hex.EncodeToString(raw)
	if err := rt.gitSourceSecrets.SetValue(r.Context(), proxyRepoSecretsKey(repo.ID), proxyRepoWebhookSecretKey, secret); err != nil {
		rt.internalError(w, "api: proxy webhook secret: store failed", err)
		return
	}
	rt.auditStack(r, auditProxyRepoWebhookRotate, map[string]any{"repo": repo.Name})
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]string{"secret": secret, "url": rt.syncHookOrigin(r) + "/api/v1/hooks/proxy-repos/" + repo.Name})
}

// handleProxyRepoWebhook only says "look": the commit and files are read from
// the git host, never from the payload. Every identity refusal is one 404.
func (rt *Router) handleProxyRepoWebhook(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	ip := clientIP(r)
	if rt.webhookIPRateLimit != nil {
		if allowed, retryAfter := rt.webhookIPRateLimit.allow(ip); !allowed {
			writeRateLimited(w, retryAfter)
			return
		}
	}
	if rt.webhookRateLimit != nil {
		if allowed, retryAfter := rt.webhookRateLimit.allow(ip + "|proxy-repo/" + name); !allowed {
			writeRateLimited(w, retryAfter)
			return
		}
	}
	maxBytes := int64(rt.proxyRepoInt(r.Context(), runtimesettings.KeyStackSyncWebhookMaxKB, 64)) << 10
	if r.ContentLength > maxBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
		return
	}
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "content type must be application/json")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBytes))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
			return
		}
		writeError(w, http.StatusBadRequest, "cannot read request body")
		return
	}

	st := rt.proxyRepos()
	var repo proxyrepo.Repo
	secret, found := "", false
	if st.store != nil && rt.gitSourceSecrets != nil {
		var ok bool
		if repo, ok, err = st.store.GetProxyRepo(r.Context(), name); err == nil && ok && repo.Enabled && repo.Name == name {
			secret, err = rt.gitSourceSecrets.Resolve(r.Context(), proxyRepoSecretsKey(repo.ID), proxyRepoWebhookSecretKey)
			found = err == nil && secret != ""
		}
	}
	provider, signed := verifyStackSyncWebhook(secret, found, body, r.Header)
	if !found || !signed {
		rt.logger.Warn("api: proxy repository webhook refused", slog.String("remote_addr", ip))
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if ignored := stackSyncIgnoredEvent(provider, r.Header); ignored != "" {
		writeJSON(w, http.StatusAccepted, map[string]string{"ignored": ignored})
		return
	}
	var push struct {
		Ref        string `json:"ref"`
		After      string `json:"after"`
		HeadCommit struct {
			Author struct {
				Name string `json:"name"`
			} `json:"author"`
		} `json:"head_commit"`
	}
	if err := json.Unmarshal(body, &push); err != nil || push.Ref == "" {
		writeError(w, http.StatusBadRequest, "malformed push payload")
		return
	}
	if push.Ref != "refs/heads/"+repo.Branch {
		writeJSON(w, http.StatusAccepted, map[string]string{"ignored": "ref"})
		return
	}
	// The cooldown comes before the delivery is claimed: a push that is not checked
	// now is not remembered, so sending it again can still start a check.
	slot, err := st.reserveCheck(r.Context(), repo.ID)
	switch {
	case errors.Is(err, proxyrepo.ErrAlreadyRunning):
		writeJSON(w, http.StatusAccepted, map[string]string{"ignored": "already_running"})
		return
	case errors.Is(err, proxyrepo.ErrBusy):
		writeJSON(w, http.StatusAccepted, map[string]string{"ignored": "busy"})
		return
	case errors.Is(err, errProxyRepoGone):
		writeError(w, http.StatusNotFound, "not found")
		return
	case errors.Is(err, errProxyRepoShutdown):
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	case err != nil:
		rt.internalError(w, "api: start proxy check failed", err)
		return
	}
	queued := false
	defer func() {
		if !queued {
			slot.done()
		}
	}()
	repo = slot.repo
	now := time.Now()
	gap := time.Duration(rt.proxyRepoInt(r.Context(), runtimesettings.KeyProxyRepoMinCheckGapSecs, 10)) * time.Second
	if now.Sub(repo.LastCheckedAt) < gap {
		writeJSON(w, http.StatusAccepted, map[string]string{"ignored": "checked_recently"})
		return
	}
	// The body is what is signed, so its hash is the id a replay cannot change.
	sum := sha256.Sum256(body)
	fresh, err := st.store.ClaimProxyDelivery(r.Context(), repo.ID, hex.EncodeToString(sum[:]), now, now.AddDate(0, 0, -rt.proxyRepoInt(r.Context(), runtimesettings.KeyProxyRepoDeliveryDays, 7)))
	if err != nil {
		rt.internalError(w, "api: record proxy delivery failed", err)
		return
	}
	if id := r.Header.Get(webhook.HeaderGitHubDelivery); fresh && id != "" && len(id) <= 100 {
		fresh, err = st.store.ClaimProxyDelivery(r.Context(), repo.ID, "id:"+id, now, time.Time{})
		if err != nil {
			rt.internalError(w, "api: record proxy delivery failed", err)
			return
		}
	}
	if !fresh {
		writeJSON(w, http.StatusAccepted, map[string]string{"ignored": "replay"})
		return
	}
	said := proxyrepo.Push{Commit: push.After, Author: push.HeadCommit.Author.Name}
	queued = true
	safego.Go("proxy repository webhook check", func() {
		defer slot.done()
		_, _ = rt.syncProxyRepo(slot.ctx, repo, proxyrepo.TriggerWebhook, said) // logged inside
	})
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "queued"})
}
