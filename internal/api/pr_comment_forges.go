package api

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/bitbucketapp"
	"github.com/glincker/levelrail/internal/bitbucketserver"
	"github.com/glincker/levelrail/internal/giteaapp"
	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/gitlabapp"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

// prCommandForge is the connected repository a comment command acts on. Every
// lookup goes to the forge itself, never to the webhook body.
type prCommandForge struct {
	repo string
	// instance is the forge's base URL.
	instance string
	// permKey identifies the commenter on this repository for the permission cache.
	permKey func(ev webhook.IssueCommentEvent) string
	// canWrite reports whether the commenter may push to the repository.
	canWrite func(ctx context.Context, ev webhook.IssueCommentEvent) (bool, error)
	pull     func(ctx context.Context, number int) (githubapp.PullRequest, error)
	reply    func(ctx context.Context, number int, body string) error
}

type gitlabCommandClient interface {
	GetProjectMember(ctx context.Context, instanceURL, accessToken, projectPath string, userID int64) (gitlabapp.Member, error)
	GetMergeRequest(ctx context.Context, instanceURL, accessToken, projectPath string, mrIID int) (gitlabapp.MergeRequest, error)
}

type giteaCommandClient interface {
	GetCollaboratorPermission(ctx context.Context, instanceURL, accessToken, fullName, login string) (giteaapp.CollaboratorPermission, error)
	GetPullRequest(ctx context.Context, instanceURL, accessToken, fullName string, number int) (giteaapp.PullRequest, error)
}

type bitbucketCommandClient interface {
	GetRepositoryUserPermission(ctx context.Context, accessToken, fullName, userUUID string) (string, error)
	GetPullRequest(ctx context.Context, accessToken, fullName string, prID int) (bitbucketapp.PullRequest, error)
}

type bitbucketServerCommandClient interface {
	CanWriteRepo(ctx context.Context, instanceURL, token, repo, username string, userID int64) (bool, error)
	GetPullRequest(ctx context.Context, instanceURL, token, repo string, prID int) (bitbucketserver.PullRequest, error)
	CreatePullRequestComment(ctx context.Context, instanceURL, token, repo string, prID int, body string) error
}

var errCommenterIdentity = errors.New("the forge answered for a different account")

// forgeLoginPattern covers GitLab and Gitea names. It holds no slash, space or
// markdown character, so a match is safe in a path and in a code span.
var forgeLoginPattern = lazyre.New(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,254}$`)

// bitbucketUUIDPattern is safe inside a quoted Bitbucket query.
var bitbucketUUIDPattern = lazyre.New(`^\{[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}\}$`)

func validCommenterLogin(ev webhook.IssueCommentEvent) bool {
	// Bitbucket is identified by account id; its name was cleaned by the parser.
	if ev.Provider == webhook.CommentProviderBitbucket {
		return ev.Commenter != "" && bitbucketUUIDPattern.MatchString(ev.CommenterAccount)
	}
	if isGitHubComment(ev) {
		return githubLoginPattern.MatchString(ev.Commenter)
	}
	return forgeLoginPattern.MatchString(ev.Commenter)
}

func isGitHubComment(ev webhook.IssueCommentEvent) bool {
	return ev.Provider == "" || ev.Provider == webhook.CommentProviderGitHub
}

// prCommentLogin is the commenter's name safe to echo or record. A valid forge
// name is kept whole, since dropping its underscore would name someone else.
func prCommentLogin(ev webhook.IssueCommentEvent) string {
	if !isGitHubComment(ev) && validCommenterLogin(ev) {
		return ev.Commenter
	}
	return sanitizeCommentText(ev.Commenter, prCommentFieldMax)
}

// prCommentActor names the commenter together with the forge that vouches for them.
func prCommentActor(ev webhook.IssueCommentEvent, login string) string {
	if isGitHubComment(ev) {
		return prCommentActorTmpl + login
	}
	// Bitbucket names are not unique, so the actor carries the account id too.
	if ev.CommenterAccount != "" {
		return ev.Provider + ":" + login + " " + ev.CommenterAccount
	}
	return ev.Provider + ":" + login
}

// prCommandActorID keeps GitHub's bare login and qualifies the other forges, so
// two people with the same name on two forges stay apart.
func prCommandActorID(ev webhook.IssueCommentEvent) string {
	if isGitHubComment(ev) {
		return ev.Commenter
	}
	if ev.CommenterAccount != "" {
		return ev.Provider + ":" + ev.CommenterAccount
	}
	return prCommentActor(ev, ev.Commenter)
}

// prCommenterKey identifies the commenter's account for limits and audit windows.
// The same login on two forges is two people. The login is only a fallback for
// payloads without a user id.
func prCommenterKey(instance string, ev webhook.IssueCommentEvent) string {
	provider := ev.Provider
	if provider == "" {
		provider = webhook.CommentProviderGitHub
	}
	who := "login:" + strings.ToLower(ev.Commenter)
	if ev.CommenterID > 0 {
		who = "id:" + strconv.FormatInt(ev.CommenterID, 10)
	}
	if ev.CommenterAccount != "" {
		who = "id:" + strings.ToLower(ev.CommenterAccount)
	}
	return provider + "|" + strings.ToLower(strings.TrimRight(instance, "/")) + "|" + who
}

// repoInstance is the host serving repoURL, known before any forge lookup.
func repoInstance(repoURL string) string {
	u, err := url.Parse(repoURL)
	if err != nil {
		return ""
	}
	return u.Host
}

// prCommandForgeFor resolves the forge that sent the comment. It is not ok when
// the app's repository is not hosted on a connected instance of that forge.
func (rt *Router) prCommandForgeFor(ctx context.Context, name string, gs store.GitSource, provider string) (prCommandForge, bool) {
	if !connectionForgeAllowed(ctx, &gs) {
		return prCommandForge{}, false
	}
	switch provider {
	case webhook.CommentProviderGitLab:
		return rt.gitlabCommandForge(ctx, name, gs)
	case webhook.CommentProviderGitea:
		return rt.giteaCommandForge(ctx, name, gs)
	case webhook.CommentProviderBitbucket:
		return rt.bitbucketCommandForge(ctx, name, gs)
	case webhook.CommentProviderBitbucketServer:
		return rt.bitbucketServerCommandForge(ctx, name, gs)
	}
	inst, token, owner, repo, ok := rt.githubTargetFor(ctx, name, gs)
	if !ok {
		return prCommandForge{}, false
	}
	return prCommandForge{
		repo:     owner + "/" + repo,
		instance: inst,
		permKey:  func(ev webhook.IssueCommentEvent) string { return owner + "/" + repo + "/" + ev.Commenter },
		canWrite: func(ctx context.Context, ev webhook.IssueCommentEvent) (bool, error) {
			return rt.githubLoginCanWrite(ctx, inst, token, owner, repo, ev.Commenter)
		},
		pull: func(ctx context.Context, number int) (githubapp.PullRequest, error) {
			return rt.githubAppClient.GetPullRequest(ctx, inst, token, owner, repo, number)
		},
		reply: func(ctx context.Context, number int, body string) error {
			_, err := rt.githubAppClient.CreateIssueComment(ctx, inst, token, owner, repo, number, body)
			return err
		},
	}, true
}

func (rt *Router) githubLoginCanWrite(ctx context.Context, inst, token, owner, repo, login string) (bool, error) {
	perm, err := rt.githubAppClient.GetCollaboratorPermission(ctx, inst, token, owner, repo, login)
	return err == nil && (perm == "admin" || perm == "write"), err
}

func (rt *Router) gitlabCommandForge(ctx context.Context, name string, gs store.GitSource) (prCommandForge, bool) {
	c, ok := rt.gitlabAppClient.(gitlabCommandClient)
	if !ok || rt.gitConnSecrets == nil {
		return prCommandForge{}, false
	}
	conn, token, err := rt.gitTokenForRepo(ctx, gitProviderGitLab, gs.RepoURL, gs.ConnectionID)
	if err != nil {
		rt.logger.Info("api: pr comment command: no usable gitlab connection", slog.String("app_name", name), slog.String("error", err.Error()))
		return prCommandForge{}, false
	}
	inst := conn.InstanceURL
	path, ok := gitlabProjectPathFromURL(gs.RepoURL, inst)
	if !ok {
		return prCommandForge{}, false
	}
	return prCommandForge{
		repo:     path,
		instance: inst,
		permKey: func(ev webhook.IssueCommentEvent) string {
			return inst + "|" + path + "|" + strconv.FormatInt(ev.CommenterID, 10) + "|" + ev.Commenter
		},
		canWrite: func(ctx context.Context, ev webhook.IssueCommentEvent) (bool, error) {
			m, err := c.GetProjectMember(ctx, inst, token, path, ev.CommenterID)
			if err != nil {
				return false, err
			}
			if m.ID != ev.CommenterID || !strings.EqualFold(m.Username, ev.Commenter) {
				return false, errCommenterIdentity
			}
			return m.State == "active" && m.AccessLevel >= gitlabapp.AccessLevelDeveloper, nil
		},
		pull: func(ctx context.Context, number int) (githubapp.PullRequest, error) {
			mr, err := c.GetMergeRequest(ctx, inst, token, path, number)
			if err != nil {
				return githubapp.PullRequest{}, err
			}
			return rt.gitlabPullRequest(ctx, inst, token, path, mr), nil
		},
		reply: func(ctx context.Context, number int, body string) error {
			_, err := rt.gitlabAppClient.CreateMergeRequestNote(ctx, inst, token, path, number, body)
			return err
		},
	}, true
}

// gitlabPullRequest maps a merge request to the shape the commands use. A
// source project that cannot be named keeps an empty head, which counts as a fork.
func (rt *Router) gitlabPullRequest(ctx context.Context, inst, token, path string, mr gitlabapp.MergeRequest) githubapp.PullRequest {
	pr := githubapp.PullRequest{Number: mr.IID, State: mr.State, Merged: mr.State == "merged", BaseRef: mr.TargetBranch, HeadRef: mr.SourceBranch, HeadSHA: mr.SHA, BaseRepoFullName: path}
	if mr.State == "opened" {
		pr.State = "open"
	}
	switch {
	case mr.SourceProjectID <= 0:
	case mr.SourceProjectID == mr.TargetProjectID:
		pr.HeadRepoFullName = path
	default:
		if p, err := rt.gitlabAppClient.GetProject(ctx, inst, token, mr.SourceProjectID); err == nil && !strings.EqualFold(p.PathWithNamespace, path) {
			pr.HeadRepoFullName = p.PathWithNamespace
		}
	}
	return pr
}

func (rt *Router) giteaCommandForge(ctx context.Context, name string, gs store.GitSource) (prCommandForge, bool) {
	c, ok := rt.giteaAppClient.(giteaCommandClient)
	if !ok || rt.gitConnSecrets == nil {
		return prCommandForge{}, false
	}
	for _, provider := range []string{gitProviderGitea, gitProviderForgejo} {
		conn, token, err := rt.gitTokenForRepo(ctx, provider, gs.RepoURL, gs.ConnectionID)
		if err != nil {
			continue
		}
		inst := conn.InstanceURL
		full, ok := giteaFullNameFromURL(gs.RepoURL, inst)
		if !ok {
			continue
		}
		return prCommandForge{
			repo:     full,
			instance: inst,
			permKey: func(ev webhook.IssueCommentEvent) string {
				return inst + "|" + full + "|" + strconv.FormatInt(ev.CommenterID, 10) + "|" + ev.Commenter
			},
			canWrite: func(ctx context.Context, ev webhook.IssueCommentEvent) (bool, error) {
				p, err := c.GetCollaboratorPermission(ctx, inst, token, full, ev.Commenter)
				if err != nil {
					return false, err
				}
				if p.User.ID != ev.CommenterID || !strings.EqualFold(p.User.Login, ev.Commenter) {
					return false, errCommenterIdentity
				}
				return p.Permission == "write" || p.Permission == "admin" || p.Permission == "owner", nil
			},
			pull: func(ctx context.Context, number int) (githubapp.PullRequest, error) {
				pr, err := c.GetPullRequest(ctx, inst, token, full, number)
				return githubapp.PullRequest(pr), err
			},
			reply: func(ctx context.Context, number int, body string) error {
				_, err := rt.giteaAppClient.CreateIssueComment(ctx, inst, token, full, number, body)
				return err
			},
		}, true
	}
	rt.logger.Info("api: pr comment command: no usable gitea connection", slog.String("app_name", name))
	return prCommandForge{}, false
}

func (rt *Router) bitbucketCommandForge(ctx context.Context, name string, gs store.GitSource) (prCommandForge, bool) {
	c, ok := rt.bitbucketAppClient.(bitbucketCommandClient)
	if !ok || rt.gitConnSecrets == nil {
		return prCommandForge{}, false
	}
	full, ok := bitbucketFullNameFromURL(gs.RepoURL)
	if !ok {
		return prCommandForge{}, false
	}
	_, token, err := rt.gitTokenForRepo(ctx, gitProviderBitbucket, gs.RepoURL, gs.ConnectionID)
	if err != nil {
		rt.logger.Info("api: pr comment command: no usable bitbucket connection", slog.String("app_name", name), slog.String("error", err.Error()))
		return prCommandForge{}, false
	}
	return prCommandForge{
		repo:     full,
		instance: "https://bitbucket.org",
		permKey: func(ev webhook.IssueCommentEvent) string {
			return "bitbucket.org|" + full + "|" + ev.CommenterAccount
		},
		canWrite: func(ctx context.Context, ev webhook.IssueCommentEvent) (bool, error) {
			perm, err := c.GetRepositoryUserPermission(ctx, token, full, ev.CommenterAccount)
			return err == nil && (perm == "write" || perm == "admin"), err
		},
		pull: func(ctx context.Context, number int) (githubapp.PullRequest, error) {
			pr, err := c.GetPullRequest(ctx, token, full, number)
			if err != nil {
				return githubapp.PullRequest{}, err
			}
			out := githubapp.PullRequest{
				Number: pr.ID, State: "closed", Merged: pr.State == "MERGED",
				HeadRef: pr.SourceBranch, HeadSHA: pr.SourceHash, HeadRepoFullName: pr.SourceRepo,
				BaseRef: pr.DestBranch, BaseRepoFullName: pr.DestRepo,
			}
			if pr.State == "OPEN" {
				out.State = "open"
			}
			return out, nil
		},
		reply: func(ctx context.Context, number int, body string) error {
			_, err := rt.bitbucketAppClient.CreatePullRequestComment(ctx, token, full, number, body)
			return err
		},
	}, true
}

func (rt *Router) bitbucketServerCommandForge(ctx context.Context, name string, gs store.GitSource) (prCommandForge, bool) {
	c, ok := rt.bitbucketServerClient.(bitbucketServerCommandClient)
	if !ok || rt.gitConnSecrets == nil {
		return prCommandForge{}, false
	}
	conn, token, err := rt.gitTokenForRepo(ctx, gitProviderBitbucketServer, gs.RepoURL, gs.ConnectionID)
	if err != nil {
		rt.logger.Info("api: pr comment command: no usable bitbucket server connection", slog.String("app_name", name), slog.String("error", err.Error()))
		return prCommandForge{}, false
	}
	host, path := repoHostAndPath(gs.RepoURL)
	full := providerRepoPath(gitProviderBitbucketServer, host, path)
	if _, _, err := bitbucketserver.SplitRepo(full); err != nil {
		return prCommandForge{}, false
	}
	inst := conn.InstanceURL
	return prCommandForge{
		repo:     full,
		instance: inst,
		permKey: func(ev webhook.IssueCommentEvent) string {
			return inst + "|" + full + "|" + strconv.FormatInt(ev.CommenterID, 10) + "|" + ev.Commenter
		},
		canWrite: func(ctx context.Context, ev webhook.IssueCommentEvent) (bool, error) {
			return c.CanWriteRepo(ctx, inst, token, full, ev.Commenter, ev.CommenterID)
		},
		pull: func(ctx context.Context, number int) (githubapp.PullRequest, error) {
			pr, err := c.GetPullRequest(ctx, inst, token, full, number)
			if err != nil {
				return githubapp.PullRequest{}, err
			}
			out := githubapp.PullRequest{
				Number: pr.ID, State: "closed", Merged: pr.State == "MERGED",
				HeadRef: pr.SourceBranch, HeadSHA: pr.SourceHash, HeadRepoFullName: pr.SourceRepo,
				BaseRef: pr.DestBranch, BaseRepoFullName: pr.DestRepo,
			}
			if pr.State == "OPEN" {
				out.State = "open"
			}
			return out, nil
		},
		reply: func(ctx context.Context, number int, body string) error {
			return c.CreatePullRequestComment(ctx, inst, token, full, number, body)
		},
	}, true
}
