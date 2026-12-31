package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sort"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/storage/memory"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/sourcecache"
)

// listBranchesFunc lists a git remote's branch names and its default branch, with
// no clone and no local checkout: exactly what `git ls-remote` does. A
// seam (the same "overridable in tests, defaults to a real
// implementation" shape fetchFunc already establishes for
// handleTriggerBuild) so dispatch-logic tests don't need real network
// access.
type listBranchesFunc func(ctx context.Context, repoURL string) (branches []string, defaultBranch string, err error)

// listRemoteBranches is the real listBranchesFunc implementation: an
// in-memory remote (memory.NewStorage(), never touching disk, since
// nothing here is ever checked out) advertised-refs listing, filtered
// down to branch refs and sorted for a stable response. No auth is
// attempted, matching this route's own scope: a public repo only, the
// same input a caller would otherwise hand-type into repo_url on
// POST /api/v1/apps/{name}/builds.
func listRemoteBranches(ctx context.Context, repoURL string) ([]string, string, error) {
	if err := build.ValidatePublicRepoURL(repoURL); err != nil {
		return nil, "", fmt.Errorf("api: list branches: %w", err)
	}
	return listRemoteBranchesUnchecked(ctx, repoURL)
}

// listRemoteBranchesUnchecked is listRemoteBranches's scheme-gate-free
// core: the actual go-git advertised-refs listing and branch filtering,
// with no restriction on repoURL's scheme. Never called directly from
// handler code; kept separate purely so tests can exercise the listing
// and filtering logic against a local temp-dir repo (a bare filesystem
// path, no scheme) without a real network dependency, the same
// tradeoff TestListRemoteBranches_Live's own doc comment already
// documents, while listRemoteBranches itself stays the only path a real
// caller-supplied repoURL can ever reach.
func listRemoteBranchesUnchecked(ctx context.Context, repoURL string) ([]string, string, error) {
	remote := git.NewRemote(memory.NewStorage(), &config.RemoteConfig{
		Name: "origin",
		URLs: []string{repoURL},
	})

	refs, err := remote.ListContext(ctx, &git.ListOptions{})
	if err != nil {
		return nil, "", fmt.Errorf("api: list branches: %q: %w", repoURL, err)
	}

	branches := make([]string, 0, len(refs))
	defaultBranch := ""
	for _, ref := range refs {
		switch {
		case ref.Name() == plumbing.HEAD && ref.Type() == plumbing.SymbolicReference:
			defaultBranch = ref.Target().Short()
		case ref.Name().IsBranch():
			branches = append(branches, ref.Name().Short())
		}
	}
	sort.Strings(branches)
	return branches, defaultBranch, nil
}

// gitBranchesRequest is POST /api/v1/git/branches's body: repo_url only,
// a body rather than a query param since repo_url can be long and can
// carry characters (colons, slashes, an embedded credential-free
// userinfo) a query string would need to escape, the same reasoning
// triggerBuildRequest.RepoURL is already a JSON body field rather than a
// path or query parameter.
type gitBranchesRequest struct {
	RepoURL string `json:"repo_url"`
}

// gitBranchesResponse is POST /api/v1/git/branches's success body.
type gitBranchesResponse struct {
	Branches []string `json:"branches"`
	// DefaultBranch is the remote HEAD target, empty when not advertised.
	DefaultBranch string `json:"default_branch,omitempty"`
}

// handleListGitBranches handles POST /api/v1/git/branches: every branch
// name a public git remote advertises, so the create-app-from-git
// wizard (web/src/components/CreateAppFromGitFields.tsx) can offer a
// real picker instead of a bare free-text ref field. Gated at
// AbilityDeploy, the same tier POST /api/v1/apps/{name}/builds itself
// requires (router.go): listing what a repo could be built from is a
// strict subset of what actually triggering that build already lets a
// caller do, so it earns no looser a gate.
//
// A private or unreachable repo is a real, expected error case, not a
// bug: it fails as 400 with a caller-actionable message, never a 500,
// since nothing about this control plane is broken when a given URL
// simply isn't a reachable public remote.
func (rt *Router) handleListGitBranches(w http.ResponseWriter, r *http.Request) {
	var req gitBranchesRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.RepoURL == "" {
		writeError(w, http.StatusBadRequest, "repo_url is required")
		return
	}

	branches, defaultBranch, err := rt.listBranches(r.Context(), req.RepoURL)
	if err != nil {
		rt.logger.Warn("api: list git branches failed", slog.String("error", err.Error()), slog.String("repo_url", redactURLCredentials(req.RepoURL)))
		writeError(w, http.StatusBadRequest, "could not list branches, confirm the repository is public and the URL is correct")
		return
	}

	writeJSON(w, http.StatusOK, gitBranchesResponse{Branches: branches, DefaultBranch: defaultBranch})
}

// resolveBranchSHAFunc resolves branch's current commit hash on repoURL's
// remote, authenticating with token when non-empty, with no clone. A seam
// (the same "overridable in tests, defaults to a real implementation"
// shape listBranchesFunc already establishes) so TriggerScheduledDeploy's
// tests don't need real network access.
type resolveBranchSHAFunc func(ctx context.Context, repoURL, branch, token string) (string, error)

// resolveRemoteBranchSHA is resolveBranchSHAFunc's real implementation:
// listRemoteBranchesUnchecked's advertised-refs listing narrowed to one
// branch's hash instead of every branch's name, authenticating the same
// way gitCheckoutWithToken does for a private repo.
func resolveRemoteBranchSHA(ctx context.Context, repoURL, branch, token string) (string, error) {
	remote := git.NewRemote(memory.NewStorage(), &config.RemoteConfig{
		Name: "origin",
		URLs: []string{repoURL},
	})
	auth, err := sourcecache.RemoteAuth(ctx, repoURL, token)
	if err != nil {
		return "", fmt.Errorf("api: resolve branch %q on %q: %w", branch, redactURLCredentials(repoURL), err)
	}
	refs, err := remote.ListContext(ctx, &git.ListOptions{Auth: auth})
	if err != nil {
		return "", fmt.Errorf("api: resolve branch %q on %q: %w", branch, redactURLCredentials(repoURL), err)
	}
	want := plumbing.NewBranchReferenceName(branch)
	for _, ref := range refs {
		if ref.Name() == want {
			return ref.Hash().String(), nil
		}
	}
	return "", fmt.Errorf("api: branch %q on %q: %w", branch, redactURLCredentials(repoURL), errRemoteBranchNotFound)
}
