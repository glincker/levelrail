package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/failsummary"
	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

const issueTitleMax = 200

// issueLinkStore is the persistence of opened issues. *store.DB satisfies it next to the app store.
type issueLinkStore interface {
	SaveIssueLink(ctx context.Context, l store.IssueLink) error
	GetIssueLink(ctx context.Context, kind, app, ref string) (store.IssueLink, error)
	ListIssueLinks(ctx context.Context, kind, app string) ([]store.IssueLink, error)
}

type githubIssueCreator interface {
	RepoIsPrivate(ctx context.Context, instanceURL, token, owner, repo string) (bool, error)
	CreateIssue(ctx context.Context, instanceURL, token, owner, repo, title, body string) (gitprovider.CreatedIssue, error)
}

type giteaIssueCreator interface {
	RepoIsPrivate(ctx context.Context, instanceURL, accessToken, fullName string) (bool, error)
	CreateIssue(ctx context.Context, instanceURL, accessToken, fullName, title, body string) (gitprovider.CreatedIssue, error)
}

type issueResource struct {
	Number int    `json:"number"`
	URL    string `json:"url"`
	Ref    string `json:"ref"`
	// Existing is true when the issue was opened before, so nothing was created.
	Existing bool `json:"existing"`
}

type issueListResource struct {
	Issues []issueResource `json:"issues"`
}

type actionItemIssueRequest struct {
	App   string `json:"app"`
	Index int    `json:"index"`
}

type actionItemIssue struct {
	Index int    `json:"index"`
	Item  string `json:"item"`
	issueResource
}

var errIssueForge = errors.New("issues can be opened on GitHub, Gitea and Forgejo repositories connected to this app")

// Every spelling a forge renders as "@", so none of them notifies anyone.
var mentionSign = lazyre.New(`(?i)@|&#0*64;|&#x0*40;|&commat;`)

// A zero-width space after the sign keeps the text readable and breaks the mention.
func defuseMentions(s string) string { return mentionSign.ReplaceAllString(s, "${0}\u200b") }

// issueText masks secrets line by line, defuses mentions and bounds the title.
func issueText(title string, body []string) (string, string) {
	// ref: 100a5b0d3dc3
	title = defuseMentions(strings.TrimSpace(failsummary.Redact(strings.ReplaceAll(title, "\n", " "))))
	if r := []rune(title); len(r) > issueTitleMax {
		title = string(r[:issueTitleMax])
	}
	for i := range body {
		body[i] = defuseMentions(failsummary.Redact(body[i]))
	}
	return title, strings.Join(body, "\n")
}

func errorIssueBody(app string, is telemetry.ErrorIssue) []string {
	at := func(ns int64) string { return time.Unix(0, ns).UTC().Format(time.RFC3339) }
	lines := []string{
		"Application: " + app,
		"Level: " + is.Level,
		fmt.Sprintf("Events: %d", is.Count),
		"First seen: " + at(is.FirstSeenNs),
		"Last seen: " + at(is.LastSeenNs),
	}
	if is.LastRelease != "" {
		lines = append(lines, "Last release: "+is.LastRelease)
	}
	return lines
}

func actionItemRef(incidentID, item string) string {
	sum := sha256.Sum256([]byte(item))
	return incidentID + "/" + hex.EncodeToString(sum[:8])
}

// issueTarget is the repository an app's issues go to.
type issueTarget struct {
	private func(ctx context.Context) (bool, error)
	create  func(ctx context.Context, title, body string) (gitprovider.CreatedIssue, error)
}

// repoIssueTarget finds the forge hosting the app's repository.
func (rt *Router) repoIssueTarget(ctx context.Context, app string) (issueTarget, error) {
	var none issueTarget
	gs, err := rt.gitSources.GetGitSource(ctx, app)
	if err != nil {
		return none, errIssueForge
	}
	if c, ok := rt.githubAppClient.(githubIssueCreator); ok {
		if inst, token, owner, repo, found := rt.githubTargetFor(ctx, app, *gs); found {
			return issueTarget{
				private: func(ctx context.Context) (bool, error) { return c.RepoIsPrivate(ctx, inst, token, owner, repo) },
				create: func(ctx context.Context, title, body string) (gitprovider.CreatedIssue, error) {
					return c.CreateIssue(ctx, inst, token, owner, repo, title, body)
				},
			}, nil
		}
	}
	c, ok := rt.giteaAppClient.(giteaIssueCreator)
	if !ok || rt.gitConnSecrets == nil {
		return none, errIssueForge
	}
	for _, provider := range []string{gitProviderGitea, gitProviderForgejo} {
		conn, token, err := rt.gitTokenForRepo(ctx, provider, gs.RepoURL, gs.ConnectionID)
		if err != nil {
			continue
		}
		if full, ok := giteaFullNameFromURL(gs.RepoURL, conn.InstanceURL); ok {
			return issueTarget{
				private: func(ctx context.Context) (bool, error) {
					return c.RepoIsPrivate(ctx, conn.InstanceURL, token, full)
				},
				create: func(ctx context.Context, title, body string) (gitprovider.CreatedIssue, error) {
					return c.CreateIssue(ctx, conn.InstanceURL, token, full, title, body)
				},
			}, nil
		}
	}
	return none, errIssueForge
}

// confirmAudience answers 409 unless the repository is private or the caller accepted that it may not be.
func (rt *Router) confirmAudience(w http.ResponseWriter, r *http.Request, app string, target issueTarget) bool {
	if r.URL.Query().Get("confirm_public") == "true" {
		return true
	}
	private, err := target.private(r.Context())
	if err == nil && private {
		return true
	}
	body := apiError{Code: "confirm_public_repo", Error: "the repository is public, so anyone can read the issue: repeat with confirm_public=true", RequestID: w.Header().Get(requestIDHeader)}
	if err != nil {
		rt.logger.Warn("api: read repository visibility failed", slog.String("app_name", app), slog.String("error", err.Error()))
		body.Code = "confirm_unknown_repo"
		body.Error = "the repository visibility could not be read, so the issue may be public: repeat with confirm_public=true"
	}
	writeJSON(w, http.StatusConflict, body)
	return false
}

func (rt *Router) writeIssueError(w http.ResponseWriter, app string, err error) {
	var apiErr *gitprovider.APIError
	switch {
	case errors.Is(err, errIssueForge):
		writeError(w, http.StatusUnprocessableEntity, errIssueForge.Error())
	case errors.Is(err, githubapp.ErrPermissionDenied):
		writeError(w, http.StatusUnprocessableEntity, "the GitHub App cannot write issues: open the App settings on GitHub, grant Issues read and write, then approve the new permission on the installation")
	case errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusForbidden || apiErr.StatusCode == http.StatusUnauthorized):
		writeError(w, http.StatusUnprocessableEntity, "the connection cannot write issues: reconnect it with permission to write issues on this repository")
	default:
		rt.logger.Warn("api: open issue failed", slog.String("app_name", app), slog.String("error", err.Error()))
		writeError(w, http.StatusBadGateway, "the repository host did not create the issue")
	}
}

// createLinkedIssue returns the stored link, or opens the issue once and stores it.
func (rt *Router) createLinkedIssue(w http.ResponseWriter, r *http.Request, link store.IssueLink, title string, body []string) {
	links, ok := rt.apps.(issueLinkStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "issue links are not available on this control plane")
		return
	}
	defer lockAppName("issue/" + link.Kind + "/" + link.AppName + "/" + link.Ref)()
	prior, err := links.GetIssueLink(r.Context(), link.Kind, link.AppName, link.Ref)
	if err == nil {
		writeJSON(w, http.StatusOK, issueResource{Number: prior.Number, URL: prior.URL, Ref: prior.Ref, Existing: true})
		return
	}
	if !errors.Is(err, store.ErrIssueLinkNotFound) {
		rt.internalError(w, "api: read issue link failed", err, slog.String("app_name", link.AppName))
		return
	}
	target, err := rt.repoIssueTarget(r.Context(), link.AppName)
	if err != nil {
		rt.writeIssueError(w, link.AppName, err)
		return
	}
	if !rt.confirmAudience(w, r, link.AppName, target) {
		return
	}
	cleanTitle, cleanBody := issueText(title, body)
	created, err := target.create(r.Context(), cleanTitle, cleanBody)
	if err != nil {
		rt.writeIssueError(w, link.AppName, err)
		return
	}
	link.Number, link.URL, link.CreatedBy, link.CreatedAt = created.Number, created.HTMLURL, rt.accessActor(r).name, time.Now()
	if err := links.SaveIssueLink(r.Context(), link); err != nil {
		rt.internalError(w, "api: save issue link failed", err, slog.String("app_name", link.AppName), slog.String("url", link.URL))
		return
	}
	writeJSON(w, http.StatusCreated, issueResource{Number: link.Number, URL: link.URL, Ref: link.Ref})
}

// handleCreateErrorIssue handles POST /api/v1/apps/{name}/errors/{fingerprint}/issue.
func (rt *Router) handleCreateErrorIssue(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.errorStoreOr501(w)
	if !ok {
		return
	}
	name, fp := r.PathValue("name"), r.PathValue("fingerprint")
	issue, _, err := st.GetErrorIssue(r.Context(), "service:"+name, fp)
	if errors.Is(err, telemetry.ErrNoErrorIssue) {
		writeError(w, http.StatusNotFound, "error issue not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: open issue: load error group failed", err, slog.String("name", name))
		return
	}
	rt.createLinkedIssue(w, r, store.IssueLink{Kind: store.IssueLinkError, AppName: name, Ref: fp}, issue.Title, errorIssueBody(name, issue))
}

// handleListErrorIssueLinks lists the repository issues linked to an app's errors.
func (rt *Router) handleListErrorIssueLinks(w http.ResponseWriter, r *http.Request) {
	links, ok := rt.apps.(issueLinkStore)
	if !ok {
		writeJSON(w, http.StatusOK, issueListResource{Issues: []issueResource{}})
		return
	}
	name := r.PathValue("name")
	rows, err := links.ListIssueLinks(r.Context(), store.IssueLinkError, name)
	if err != nil {
		rt.internalError(w, "api: list issue links failed", err, slog.String("name", name))
		return
	}
	out := issueListResource{Issues: make([]issueResource, 0, len(rows))}
	for _, l := range rows {
		out.Issues = append(out.Issues, issueResource{Number: l.Number, URL: l.URL, Ref: l.Ref, Existing: true})
	}
	writeJSON(w, http.StatusOK, out)
}

// handleCreateActionItemIssue opens a repository issue for a post-mortem action item.
func (rt *Router) handleCreateActionItemIssue(w http.ResponseWriter, r *http.Request) {
	var req actionItemIssueRequest
	if !decodeReq(w, r, &req) {
		return
	}
	pm, inc, ok := rt.postmortemReady(w, r)
	if !ok {
		return
	}
	if req.App == "" {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if !rt.authorizeRefs(w, r, AbilityWriteSensitive, notFoundAs(http.StatusNotFound, "app not found"), appRef(req.App)) || !rt.authorizeAgentRefs(w, r, appRef(req.App)) {
		return
	}
	p, err := pm.GetIncidentPostmortem(r.Context(), inc.ID)
	if err != nil {
		rt.writePostmortemErr(w, err, "api: open issue: load postmortem failed")
		return
	}
	if req.Index < 0 || req.Index >= len(p.ActionItems) {
		writeError(w, http.StatusBadRequest, "index does not name an action item")
		return
	}
	item := p.ActionItems[req.Index]
	body := []string{"Action item from the post-mortem of: " + inc.Title, "", item}
	rt.createLinkedIssue(w, r, store.IssueLink{Kind: store.IssueLinkActionItem, AppName: req.App, Ref: actionItemRef(inc.ID, item)}, item, body)
}

// handleListActionItemIssues lists the repository issues linked to post-mortem action items.
func (rt *Router) handleListActionItemIssues(w http.ResponseWriter, r *http.Request) {
	pm, inc, ok := rt.postmortemReady(w, r)
	if !ok {
		return
	}
	app := r.URL.Query().Get("app")
	if !rt.authorizeRefs(w, r, AbilityRead, notFoundAs(http.StatusNotFound, "app not found"), appRef(app)) {
		return
	}
	links, ok := rt.apps.(issueLinkStore)
	if app == "" || !ok {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	p, err := pm.GetIncidentPostmortem(r.Context(), inc.ID)
	if err != nil {
		rt.writePostmortemErr(w, err, "api: list issues: load postmortem failed")
		return
	}
	out := []actionItemIssue{}
	for i, item := range p.ActionItems {
		l, err := links.GetIssueLink(r.Context(), store.IssueLinkActionItem, app, actionItemRef(inc.ID, item))
		if errors.Is(err, store.ErrIssueLinkNotFound) {
			continue
		}
		if err != nil {
			rt.internalError(w, "api: list issues failed", err)
			return
		}
		out = append(out, actionItemIssue{Index: i, Item: item, issueResource: issueResource{Number: l.Number, URL: l.URL, Ref: l.Ref, Existing: true}})
	}
	writeJSON(w, http.StatusOK, map[string][]actionItemIssue{"issues": out})
}
