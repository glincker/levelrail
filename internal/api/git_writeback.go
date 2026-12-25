package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/deploy/secretscan"
	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/gitwriteback"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// gitWriteTokenPermissions is the least a commit and a pull request need.
var gitWriteTokenPermissions = map[string]string{"contents": "write", "pull_requests": "write", "metadata": "read"}

// gitWritebackConnector yields a provider and a short lived token for one repository.
type gitWritebackConnector interface {
	connect(ctx context.Context, owner, repo string, write bool) (gitwriteback.Provider, string, error)
}

type githubWritebackConnector struct{ rt *Router }

func (c githubWritebackConnector) connect(ctx context.Context, owner, repo string, write bool) (gitwriteback.Provider, string, error) {
	// ref: ed1d869597d8
	instanceURL, _, _, err := c.rt.githubAppInstallationFor(ctx, owner)
	if err != nil {
		return nil, "", err
	}
	perms := cloneTokenPermissions
	if write {
		perms = gitWriteTokenPermissions
	}
	tok, err := c.rt.mintGitHubAppRepoToken(ctx, owner, repo, perms)
	if err != nil {
		return nil, "", err
	}
	client := c.rt.githubClientForWriteback()
	return &gitwriteback.GitHub{HTTP: client.HTTP, API: client.APIBaseURL(instanceURL)}, tok, nil
}

// writebackConnector is the GitHub App connector; tests replace it.
func (rt *Router) writebackConnector() gitWritebackConnector {
	if rt.gitWriteback != nil {
		return rt.gitWriteback
	}
	return githubWritebackConnector{rt: rt}
}

func (rt *Router) connectWriteback(ctx context.Context, owner, repo string, write bool) (gitwriteback.Provider, string, error) {
	prov, tok, err := rt.writebackConnector().connect(ctx, owner, repo, write)
	if err != nil && appUnavailable(err) {
		if ssh, ok := rt.sshWritebackProvider(ctx, owner, repo); ok {
			return ssh, "", nil
		}
	}
	return prov, tok, err
}

// writebackError maps a connector or provider failure to a response.
func (rt *Router) writebackError(w http.ResponseWriter, logMsg string, err error) {
	switch {
	case errors.Is(err, errGitConnNone), errors.Is(err, store.ErrGitConnectionNotFound), errors.Is(err, errGitConnNotAuthorized):
		rt.writeGitConnTokenError(w, logMsg, err)
	case errors.Is(err, gitwriteback.ErrNotFound):
		writeError(w, http.StatusNotFound, "not found in the repository")
	case errors.Is(err, gitwriteback.ErrNeedsWriteApp):
		writeError(w, http.StatusConflict, "the GitHub App, access token or connected account lacks write access: accept the permission update on GitHub, or reconnect with a token that can write")
	case errors.Is(err, gitwriteback.ErrPullRequestUnsupported):
		writeError(w, http.StatusNotImplemented, "a deploy key can push a branch but cannot open a pull request: open it on the git host")
	case errors.Is(err, gitwriteback.ErrUnsupported):
		writeError(w, http.StatusNotImplemented, "this git host cannot start a branch from a chosen commit, update it or make the change by hand")
	case errors.Is(err, errGitHubAppNotConnected), errors.Is(err, errGitHubAppNotInstalled):
		rt.writeGitHubAppTokenError(w, logMsg, err)
	default:
		if !rt.writeGitConnError(w, err) {
			rt.internalError(w, logMsg, err)
		}
	}
}

func (rt *Router) writebackSettings(ctx context.Context, repo gitwriteback.Repo) (gitwriteback.Identity, gitwriteback.Limits) {
	s := rt.runtimeSettings
	if s == nil {
		return gitwriteback.Identity{Name: "levelrail-bot", Email: "levelrail-bot@users.noreply.github.com"},
			gitwriteback.Limits{MaxFiles: 20, MaxFileBytes: 524288, BranchPrefix: "levelrail/"}
	}
	id := gitwriteback.AuthorFor(repo, s.String(ctx, runtimesettings.KeyGitAuthorName), s.String(ctx, runtimesettings.KeyGitAuthorEmail), s.List(ctx, runtimesettings.KeyGitAuthorOverrides))
	return id, gitwriteback.Limits{
		MaxFiles:     s.Int(ctx, runtimesettings.KeyGitWritebackMaxFiles),
		MaxFileBytes: s.Int(ctx, runtimesettings.KeyGitWritebackMaxBytes),
		BranchPrefix: s.String(ctx, runtimesettings.KeyGitWritebackPrefix),
	}
}

func writebackRepo(r *http.Request) gitwriteback.Repo {
	return gitwriteback.Repo{Owner: r.PathValue("owner"), Name: r.PathValue("repo")}
}

// handleGitFileGet reads one file of a connected repository at a branch, tag or commit.
func (rt *Router) handleGitFileGet(w http.ResponseWriter, r *http.Request) {
	forge, repo, ok := writebackTarget(w, r)
	if !ok {
		return
	}
	p := r.URL.Query().Get("path")
	if p == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}
	cred, err := rt.connectForge(r.Context(), forge, repo, false)
	if err != nil {
		rt.writebackError(w, "api: git file: connect failed", err)
		return
	}
	f, err := cred.prov.GetFile(r.Context(), cred.tok, repo, r.URL.Query().Get("ref"), p)
	if err != nil {
		rt.writebackError(w, "api: git file: read failed", err)
		return
	}
	writeJSON(w, http.StatusOK, f)
}

// handleGitAuthor reports the bot identity and limits a commit to this repository would use.
func (rt *Router) handleGitAuthor(w http.ResponseWriter, r *http.Request) {
	id, lim := rt.writebackSettings(r.Context(), writebackRepo(r))
	writeJSON(w, http.StatusOK, map[string]any{
		"author": id, "max_files": lim.MaxFiles, "max_file_bytes": lim.MaxFileBytes, "branch_prefix": lim.BranchPrefix,
	})
}

// handleGitTree lists the entries of one directory of a connected repository.
func (rt *Router) handleGitTree(w http.ResponseWriter, r *http.Request) {
	forge, repo, ok := writebackTarget(w, r)
	if !ok {
		return
	}
	cred, err := rt.connectForge(r.Context(), forge, repo, false)
	if err != nil {
		rt.writebackError(w, "api: git tree: connect failed", err)
		return
	}
	entries, err := cred.prov.ListDir(r.Context(), cred.tok, repo, r.URL.Query().Get("ref"), r.URL.Query().Get("path"))
	if err != nil {
		rt.writebackError(w, "api: git tree: list failed", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
}

type gitCommitBody struct {
	Base    string                `json:"base"`
	Branch  string                `json:"branch"`
	Message string                `json:"message"`
	Changes []gitwriteback.Change `json:"changes"`
	OpenPR  bool                  `json:"open_pr"`
	PRTitle string                `json:"pr_title"`
	PRBody  string                `json:"pr_body"`
	// baseSHA pins the commit the changes were computed from. Never client input.
	baseSHA string
}

type gitCommitResponse struct {
	gitwriteback.CommitResult
	PullRequest *gitwriteback.PullRequest `json:"pull_request,omitempty"`
	// PRNote explains a skipped pull request; Via says which credential wrote.
	PRNote string `json:"pr_note,omitempty"`
	Via    string `json:"via,omitempty"`
}

type gitRefusalResponse struct {
	Error    string                 `json:"error"`
	Refusals []gitwriteback.Refusal `json:"refusals"`
	Findings []gitwriteback.Finding `json:"findings,omitempty"`
}

// handleGitCommit commits file changes to a branch under the bot identity, refusing credentials and the default branch, and can open a pull request.
func (rt *Router) handleGitCommit(w http.ResponseWriter, r *http.Request) {
	forge, repo, ok := writebackTarget(w, r)
	if !ok {
		return
	}
	body, ok := decodeJSON[gitCommitBody](w, r, rt.maxBodyBytes(r.Context()))
	if !ok {
		return
	}
	if resp, ok := rt.commitAndOpenPR(w, r, forge, repo, body); ok {
		writeJSON(w, http.StatusCreated, resp)
	}
}

// commitAndOpenPR runs the shared write path. On any failure it has already written the response and reports false.
func (rt *Router) commitAndOpenPR(w http.ResponseWriter, r *http.Request, forge writebackForge, repo gitwriteback.Repo, body gitCommitBody) (gitCommitResponse, bool) {
	cred, err := rt.connectForge(r.Context(), forge, repo, true)
	if err != nil {
		rt.writebackError(w, "api: git commit: connect failed", err)
		return gitCommitResponse{}, false
	}
	return rt.writeAndOpenPR(w, r, repo, body, cred)
}

// gitWriteCredential is the connection one write uses.
type gitWriteCredential struct {
	prov gitwriteback.Provider
	tok  string
	via  string
	// forge names the provider and the resolved connection for the audit trail.
	forge writebackForge
	// anyDeployKey lets a refused write fall back to a deploy key stored for the
	// same repository by any app. Off for writes bound to one app's connection.
	anyDeployKey bool
}

// writeAndOpenPR commits with cred and opens the pull request when asked.
func (rt *Router) writeAndOpenPR(w http.ResponseWriter, r *http.Request, repo gitwriteback.Repo, body gitCommitBody, cred gitWriteCredential) (gitCommitResponse, bool) {
	id, lim := rt.writebackSettings(r.Context(), repo)
	if body.Branch == "" {
		body.Branch = lim.BranchPrefix + time.Now().UTC().Format("20060102-150405")
	}
	prov, tok := cred.prov, cred.tok
	req := gitwriteback.CommitRequest{Repo: repo, Base: body.Base, Branch: body.Branch, Message: body.Message, Changes: body.Changes, Author: id, BaseSHA: body.baseSHA}
	out, err := gitwriteback.Write(r.Context(), prov, tok, req, lim, secretscan.DefaultLimits())
	if cred.anyDeployKey && errors.Is(err, gitwriteback.ErrNeedsWriteApp) {
		if ssh, ok := rt.sshWritebackProvider(r.Context(), repo.Owner, repo.Name); ok {
			prov, tok = ssh, ""
			out, err = gitwriteback.Write(r.Context(), prov, tok, req, lim, secretscan.DefaultLimits())
		}
	}
	_, viaKey := prov.(*gitwriteback.SSH)
	paths := changePaths(body.Changes)
	if err != nil {
		rt.writebackError(w, "api: git commit: write failed", err)
		return gitCommitResponse{}, false
	}
	if len(out.Refusals) > 0 {
		detail := cred.forge.auditDetail(repo)
		detail["branch"], detail["files"], detail["refusals"], detail["findings"] = body.Branch, paths, out.Refusals, out.Findings
		rt.auditGitWrite(r, "git.commit.refused", detail)
		writeJSON(w, http.StatusUnprocessableEntity, gitRefusalResponse{Error: "commit refused", Refusals: out.Refusals, Findings: out.Findings})
		return gitCommitResponse{}, false
	}
	resp := gitCommitResponse{CommitResult: out.Result, Via: cred.via}
	detail := cred.forge.auditDetail(repo)
	detail["branch"], detail["base"], detail["commit_sha"], detail["files"] = out.Result.Branch, out.Result.Base, out.Result.CommitSHA, paths
	if viaKey {
		resp.Via, detail["via"] = "deploy_key", "deploy_key"
	}
	if body.OpenPR {
		pr, perr := prov.OpenPullRequest(r.Context(), tok, gitwriteback.PullRequestRequest{Repo: repo, Head: out.Result.Branch, Base: out.Result.Base, Title: prTitle(body), Body: body.PRBody})
		if errors.Is(perr, gitwriteback.ErrPullRequestUnsupported) {
			resp.PRNote = "a deploy key can push a branch but cannot open a pull request: open it on the git host"
			perr = nil
		}
		if perr != nil {
			rt.auditGitWrite(r, "git.commit", detail)
			rt.writebackError(w, "api: git commit: open pull request failed", perr)
			return gitCommitResponse{}, false
		}
		if resp.PRNote == "" {
			resp.PullRequest = &pr
			detail["pr"] = pr.Number
		}
	}
	rt.auditGitWrite(r, "git.commit", detail)
	return resp, true
}

func prTitle(b gitCommitBody) string {
	if b.PRTitle != "" {
		return b.PRTitle
	}
	first, _, _ := strings.Cut(b.Message, "\n")
	return first
}

type gitPullBody struct {
	Head  string `json:"head"`
	Base  string `json:"base"`
	Title string `json:"title"`
	Body  string `json:"body"`
}

// handleGitPullOpen opens a pull request from an existing branch.
func (rt *Router) handleGitPullOpen(w http.ResponseWriter, r *http.Request) {
	forge, repo, ok := writebackTarget(w, r)
	if !ok {
		return
	}
	body, ok := decodeJSON[gitPullBody](w, r, rt.maxBodyBytes(r.Context()))
	if !ok {
		return
	}
	if body.Head == "" || strings.TrimSpace(body.Title) == "" {
		writeError(w, http.StatusBadRequest, "head and title are required")
		return
	}
	cred, err := rt.connectForge(r.Context(), forge, repo, true)
	if err != nil {
		rt.writebackError(w, "api: git pull: connect failed", err)
		return
	}
	pr, err := cred.prov.OpenPullRequest(r.Context(), cred.tok, gitwriteback.PullRequestRequest{Repo: repo, Head: body.Head, Base: body.Base, Title: body.Title, Body: body.Body})
	if err != nil {
		rt.writebackError(w, "api: git pull: open failed", err)
		return
	}
	detail := cred.forge.auditDetail(repo)
	detail["head"], detail["base"], detail["pr"] = pr.Head, pr.Base, pr.Number
	rt.auditGitWrite(r, "git.pr.open", detail)
	writeJSON(w, http.StatusCreated, pr)
}

func changePaths(cs []gitwriteback.Change) []string {
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		out = append(out, c.Path)
	}
	return out
}

// auditGitWrite records one write-back event. The detail carries paths and
// ids only, never file contents or tokens.
func (rt *Router) auditGitWrite(r *http.Request, action string, detail map[string]any) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		return
	}
	actorType, actorID, actorName, _ := rt.currentActor(r)
	raw, _ := json.Marshal(detail)
	entry := store.AuditEntry{
		ID: id, ActorType: actorType, ActorID: actorID, ActorName: actorName, Ability: AbilityWriteSensitive,
		Method: r.Method, Path: auditRequestPath(r.URL.Path), StatusCode: http.StatusOK, RemoteAddr: clientIP(r),
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action: action, Detail: string(raw),
	}
	if actorType == store.PrincipalTypeToken {
		entry.AgentName = agentNameFrom(r.Context())
		entry.AgentClient = sanitizeAgentClient(r.Header.Get(AgentClientHeader))
	}
	if err := rt.auditLog.SaveAuditEntry(r.Context(), entry); err != nil {
		rt.logger.Warn("api: git write audit failed", slog.String("action", action), slog.String("error", err.Error()))
	}
}

// githubClientForWriteback reuses the router's guarded GitHub client; test doubles fall back to a fresh one.
func (rt *Router) githubClientForWriteback() *githubapp.Client {
	if c, ok := rt.githubAppClient.(*githubapp.Client); ok {
		return c
	}
	return githubapp.NewClient()
}
