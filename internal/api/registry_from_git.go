package api

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/connhub"
	"github.com/glincker/levelrail/internal/store"
)

// consumerRegistry asks which saved git tokens can also sign in to a container registry.
const consumerRegistry = "registry"

// gitConnectionIDKey records, in a login's own secrets namespace, which connection lent its token.
const gitConnectionIDKey = "git_connection_id"

const registryFromGitRootMsg = "using a git connection's token needs the root ability, the same as connecting it"

// gitRegistries maps a public forge to its registry and the token scopes that allow pulling.
var gitRegistries = []struct {
	provider, gitHost, registryHost string
	scopes                          []string
}{
	{gitProviderGitHub, "github.com", "ghcr.io", []string{"read:packages", "write:packages"}},
	{gitProviderGitLab, "gitlab.com", "registry.gitlab.com", []string{"read_registry", "api"}},
}

// registryHostForGit returns "" when c's token cannot sign in to a registry. Only pasted
// tokens qualify (OAuth ones expire), and unreported scopes are given the benefit of the doubt.
func registryHostForGit(c store.GitConnection) string {
	// ref: 500a6d55d021
	if c.ClientID != "" {
		return ""
	}
	granted := strings.FieldsFunc(c.Scopes, func(r rune) bool { return r == ' ' || r == ',' })
	for _, g := range gitRegistries {
		if c.Provider != g.provider || !strings.EqualFold(c.Host, g.gitHost) {
			continue
		}
		if len(granted) > 0 && !slices.ContainsFunc(granted, func(s string) bool { return slices.Contains(g.scopes, s) }) {
			return ""
		}
		return g.registryHost
	}
	return ""
}

func (rt *Router) gitTokenSaved(ctx context.Context, c store.GitConnection) (bool, error) {
	return rt.gitConnSecrets.Exists(ctx, c.SecretsKey, gitConnAccessTokenKey)
}

// writeRegistryGitSources lists the git connections usable for registryHost. No secret is returned.
func (rt *Router) writeRegistryGitSources(w http.ResponseWriter, r *http.Request, registryHost string) {
	out := connhub.ReuseList{Candidates: []connhub.Reusable{}}
	if rt.gitConns == nil || rt.gitConnSecrets == nil || !rt.callerIsRoot(r) {
		writeJSON(w, http.StatusOK, out)
		return
	}
	conns, err := rt.gitConns.ListGitConnections(r.Context(), "")
	if err != nil {
		rt.internalError(w, "api: registry sources: list git connections failed", err)
		return
	}
	for _, c := range conns {
		if registryHostForGit(c) != registryHost {
			continue
		}
		saved, err := rt.gitTokenSaved(r.Context(), c)
		if err != nil {
			rt.internalError(w, "api: registry sources: check token failed", err)
			return
		}
		if !saved {
			continue
		}
		out.Candidates = append(out.Candidates, connhub.Reusable{
			Candidate: connhub.Candidate{Ref: c.ID, Provider: c.Provider, OwnerLabel: c.AccountName},
			Label:     c.Label, Warnings: []string{},
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// fillRegistryFromGit copies the connection's account and token into req. The host is pinned
// to the forge's own registry so the token cannot be sent anywhere else. It writes the answer itself.
func (rt *Router) fillRegistryFromGit(w http.ResponseWriter, r *http.Request, req *createRegistryCredentialRequest) bool {
	if req.Username != "" || req.Password != "" || req.Preset != "" {
		writeError(w, http.StatusBadRequest, "use_connection cannot be combined with a username, password or preset")
		return false
	}
	if !rt.callerIsRoot(r) {
		writeError(w, http.StatusForbidden, registryFromGitRootMsg)
		return false
	}
	if rt.gitConns == nil || rt.gitConnSecrets == nil {
		writeError(w, http.StatusNotImplemented, "git connections are not configured on this control plane")
		return false
	}
	conn, token, err := rt.gitConnToken(r.Context(), req.UseConnection)
	if err != nil {
		rt.logger.Warn("api: registry credential: git connection token unavailable", "connection", req.UseConnection, "error", err.Error())
		writeError(w, http.StatusBadRequest, "this git connection has no usable token, reconnect it")
		return false
	}
	host := registryHostForGit(conn)
	if host == "" || host != req.RegistryHost {
		writeError(w, http.StatusBadRequest, "this git connection cannot sign in to that registry")
		return false
	}
	req.Username, req.Password = conn.AccountName, token
	return true
}

// lentRegistryCredentials lists the registry logins holding connectionID's token.
func (rt *Router) lentRegistryCredentials(ctx context.Context, connectionID string) ([]store.RegistryCredential, error) {
	if rt.registryCredentials == nil || rt.registryCredentialSecrets == nil {
		return nil, nil
	}
	all, err := rt.registryCredentials.ListRegistryCredentials(ctx)
	if err != nil {
		return nil, fmt.Errorf("list registry credentials: %w", err)
	}
	var out []store.RegistryCredential
	for _, c := range all {
		// A login that was never lent has no value here, which Resolve reports as an error.
		id, err := rt.registryCredentialSecrets.Resolve(ctx, store.RegistryCredentialSecretsKey(c.ID), gitConnectionIDKey)
		if err == nil && id == connectionID {
			out = append(out, c)
		}
	}
	return out, nil
}

// syncLentRegistryTokens gives a connection's new token to the registry logins that use it.
func (rt *Router) syncLentRegistryTokens(ctx context.Context, connectionID, token string) {
	rt.registryCredentialMu.Lock()
	defer rt.registryCredentialMu.Unlock()
	creds, err := rt.lentRegistryCredentials(ctx, connectionID)
	if err != nil {
		rt.logger.Error("api: update registry logins of a git connection failed", "connection", connectionID, "error", err.Error())
		return
	}
	for _, c := range creds {
		if err := rt.registryCredentialSecrets.SetValue(ctx, store.RegistryCredentialSecretsKey(c.ID), "password", token); err != nil {
			rt.logger.Error("api: update registry login token failed", "credential", c.ID, "error", err.Error())
		}
	}
}

// lentRegistryNote warns at disconnect that copies of the token stay behind.
func (rt *Router) lentRegistryNote(ctx context.Context, connectionID string) string {
	creds, err := rt.lentRegistryCredentials(ctx, connectionID)
	if err != nil {
		rt.logger.Warn("api: list registry logins of a git connection failed", "connection", connectionID, "error", err.Error())
		return ""
	}
	if len(creds) == 0 {
		return ""
	}
	names := make([]string, 0, len(creds))
	for _, c := range creds {
		names = append(names, c.Name)
	}
	return " Registry logins still hold this token: " + strings.Join(names, ", ") + ". Delete them or set a new password."
}
