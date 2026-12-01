package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"

	"golang.org/x/crypto/ssh"

	"github.com/glincker/levelrail/internal/commitsig"
	"github.com/glincker/levelrail/internal/store"
)

// Typed refusal codes, shown in webhook responses and deploy attempt notes.
const (
	errCodeCommitUnsigned     = "commit_signature_unsigned"
	errCodeCommitUnknownKey   = "commit_signature_unknown_key"
	errCodeCommitBadSignature = "commit_signature_invalid"
	errCodeCommitUnsupported  = "commit_signature_unsupported"
	errCodeCommitUnverifiable = "commit_signature_unverifiable"

	envCommitSigningMaxKeys     = "APP_COMMIT_SIGNING_MAX_KEYS"
	defaultCommitSigningMaxKeys = 50
)

// commitSigningStore is the optional store surface for the signed-commit policy.
type commitSigningStore interface {
	GetCommitSigning(ctx context.Context, name string) (store.CommitSigning, error)
	SaveCommitSigning(ctx context.Context, s store.CommitSigning) error
}

type commitSigningResource struct {
	Required    bool     `json:"required"`
	AllowedKeys []string `json:"allowed_keys"`
}

func commitSigningMaxKeys() int {
	if n, err := strconv.Atoi(os.Getenv(envCommitSigningMaxKeys)); err == nil && n > 0 {
		return n
	}
	return defaultCommitSigningMaxKeys
}

// handleGetCommitSigning handles GET /api/v1/apps/{name}/commit-signing.
func (rt *Router) handleGetCommitSigning(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.apps.(commitSigningStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "commit signing is not available on this store")
		return
	}
	p, err := st.GetCommitSigning(r.Context(), r.PathValue("name"))
	if err != nil {
		rt.internalError(w, "api: get commit signing failed", err, slog.String("name", r.PathValue("name")))
		return
	}
	writeJSON(w, http.StatusOK, toCommitSigningResource(p))
}

func toCommitSigningResource(p store.CommitSigning) commitSigningResource {
	keys := p.AllowedKeys
	if keys == nil {
		keys = []string{}
	}
	return commitSigningResource{Required: p.Required, AllowedKeys: keys}
}

// handlePutCommitSigning handles PUT /api/v1/apps/{name}/commit-signing.
func (rt *Router) handlePutCommitSigning(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.apps.(commitSigningStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "commit signing is not available on this store")
		return
	}
	name := r.PathValue("name")
	if _, err := rt.apps.GetDesiredService(r.Context(), name); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: put commit signing: load app failed", err, slog.String("name", name))
		return
	}
	var req commitSigningResource
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if len(req.AllowedKeys) > commitSigningMaxKeys() {
		writeError(w, http.StatusBadRequest, "too many allowed keys")
		return
	}
	keys := make([]string, 0, len(req.AllowedKeys))
	for _, k := range req.AllowedKeys {
		k = strings.TrimSpace(k)
		if _, _, _, _, err := ssh.ParseAuthorizedKey([]byte(k)); err != nil {
			writeError(w, http.StatusBadRequest, "allowed_keys must be authorized_keys formatted SSH public keys")
			return
		}
		keys = append(keys, k)
	}
	if req.Required && len(keys) == 0 {
		writeError(w, http.StatusBadRequest, "requiring signed commits needs at least one allowed key")
		return
	}
	p := store.CommitSigning{AppName: name, Required: req.Required, AllowedKeys: keys}
	if err := st.SaveCommitSigning(r.Context(), p); err != nil {
		rt.internalError(w, "api: put commit signing failed", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, toCommitSigningResource(p))
}

// commitSigningCode maps a commitsig outcome to a refusal code, empty when allowed.
func commitSigningCode(outcome string) string {
	switch outcome {
	case commitsig.OutcomeAllowed:
		return ""
	case commitsig.OutcomeUnsigned:
		return errCodeCommitUnsigned
	case commitsig.OutcomeUnknownKey:
		return errCodeCommitUnknownKey
	case commitsig.OutcomeUnsupport:
		return errCodeCommitUnsupported
	default:
		return errCodeCommitBadSignature
	}
}

// commitSigningRefusal verifies sha against the app's policy locally, never
// trusting a provider's verified flag. It returns a refusal code and message,
// or empty strings when the push may deploy. A commit that cannot be fetched is refused.
func (rt *Router) commitSigningRefusal(ctx context.Context, name, sha string) (string, string) {
	st, ok := rt.apps.(commitSigningStore)
	if !ok || sha == "" || rt.sourceCache == nil || rt.gitSources == nil {
		return "", ""
	}
	policy, err := st.GetCommitSigning(ctx, name)
	if err != nil {
		rt.logger.Error("api: commit signing: load policy failed", slog.String("name", name), slog.String("error", err.Error()))
		return errCodeCommitUnverifiable, "refused: " + errCodeCommitUnverifiable + ": the signing policy could not be read\n"
	}
	if !policy.Required {
		return "", ""
	}
	gs, err := rt.gitSources.GetGitSource(ctx, name)
	if err != nil || gs == nil {
		return errCodeCommitUnverifiable, "refused: " + errCodeCommitUnverifiable + ": the git source could not be read\n"
	}
	token, _ := rt.resolveGitSourceDeployToken(ctx, name)
	raw, err := rt.sourceCache.CommitObject(rt.withSSHDeployKey(ctx, gs.RepoURL), gs.RepoURL, sha, token)
	if err != nil {
		rt.logger.Warn("api: commit signing: fetch commit failed", slog.String("name", name), slog.String("error", err.Error()))
		return errCodeCommitUnverifiable, "refused: " + errCodeCommitUnverifiable + ": commit " + webhookShortSHA(sha) + " could not be fetched to check its signature\n"
	}
	if code := commitSigningCode(commitsig.Check(raw, policy.AllowedKeys)); code != "" {
		return code, "refused: " + code + ": commit " + webhookShortSHA(sha) + " is not signed by an allowed key\n"
	}
	return "", ""
}
