package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/store"
)

// githubReleaser is the part of the GitHub client a release step needs.
type githubReleaser interface {
	ReleaseByTag(ctx context.Context, instanceURL, token, owner, repo, tag string) (githubapp.Release, bool, error)
	LatestRelease(ctx context.Context, instanceURL, token, owner, repo string) (githubapp.Release, bool, error)
	TagCommit(ctx context.Context, instanceURL, token, owner, repo, tag string) (string, error)
	CommitsBetween(ctx context.Context, instanceURL, token, owner, repo, base, head string) ([]githubapp.ReleaseCommit, int, bool, error)
	CreateDraftRelease(ctx context.Context, instanceURL, token, owner, repo string, req githubapp.DraftReleaseRequest) (githubapp.Release, error)
}

var releaseTokenPermissions = map[string]string{"contents": "write", "metadata": "read"}

var errReleaseNeedsApp = errors.New("a release needs the GitHub App, connect GitHub in the git settings first")

var errReleaseNeedsAppSource = errors.New("this app's repository was connected by a team member, who may not use the GitHub App; an instance administrator has to connect it again before it can draft releases")

const (
	msgReleaseTeamScoped = "release steps write through the GitHub App, which only instance administrators and default team members may use"
	msgReleaseAgent      = "release steps write to the repository, so a person has to save and start this pipeline, not an agent"
)

var errReleaseNeedsWrite = errors.New("the connected GitHub App may not write to this repository; give it the contents write permission in GitHub, accept the change, then run this again")

// DraftRelease implements pipeline.OpsActions: a draft GitHub release on the app's own connected
// repository, and only there. It never publishes, so whoever started the run, a person decides.
func (rt *Router) DraftRelease(ctx context.Context, req pipeline.ReleaseRequest, log func(string)) (string, error) {
	if rt.gitSources == nil {
		return "", errors.New("git sources are not configured on this control plane")
	}
	gs, err := rt.gitSources.GetGitSource(ctx, req.App)
	if errors.Is(err, store.ErrGitSourceNotFound) || (err == nil && gs == nil) {
		return "", errors.New("this app has no connected repository")
	}
	if err != nil {
		return "", fmt.Errorf("load git source: %w", err)
	}
	// A team member chose this URL, so the App must not write to it on their behalf.
	if !gs.AppAuth {
		return "", errReleaseNeedsAppSource
	}
	conn, err := rt.gitHubInstance(ctx)
	if err != nil {
		return "", err
	}
	owner, repo, ok := githubOwnerRepoFromURL(gs.RepoURL, conn)
	if !ok {
		return "", errors.New("release steps work for repositories on the connected GitHub only")
	}
	token, err := rt.mintGitHubAppRepoToken(ctx, owner, repo, releaseTokenPermissions)
	if err != nil {
		return "", releaseAPIError(err)
	}
	rel, created, err := draftGitHubRelease(ctx, rt.githubClientForWriteback(), releaseTarget{conn, token, owner, repo}, req, log)
	if err != nil {
		return "", releaseAPIError(err)
	}
	if !created {
		log("release " + req.Tag + " is already published, left as it is: " + rel.HTMLURL)
		return rel.HTMLURL, nil
	}
	log("drafted release " + req.Tag + ", publish it on GitHub: " + rel.HTMLURL)
	rt.auditGitRelease(ctx, req, owner+"/"+repo)
	return rel.HTMLURL, nil
}

// gitHubInstance returns the URL of the connected GitHub instance.
func (rt *Router) gitHubInstance(ctx context.Context) (string, error) {
	if rt.githubApp == nil {
		return "", errReleaseNeedsApp
	}
	conn, err := rt.githubApp.GetGitHubAppConnection(ctx)
	if errors.Is(err, store.ErrGitHubAppConnectionNotFound) {
		return "", errReleaseNeedsApp
	}
	if err != nil {
		return "", fmt.Errorf("load the GitHub connection: %w", err)
	}
	if conn.InstanceURL == "" {
		return "https://github.com", nil
	}
	return conn.InstanceURL, nil
}

// releaseAPIError says what to do about a missing permission, and keeps other errors as they are.
func releaseAPIError(err error) error {
	var apiErr *gitprovider.APIError
	if errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusForbidden || strings.Contains(strings.ToLower(apiErr.Body), "permission")) {
		return errReleaseNeedsWrite
	}
	return err
}

type releaseTarget struct{ instanceURL, token, owner, repo string }

func draftGitHubRelease(ctx context.Context, c githubReleaser, t releaseTarget, req pipeline.ReleaseRequest, log func(string)) (rel githubapp.Release, created bool, err error) {
	at, err := c.TagCommit(ctx, t.instanceURL, t.token, t.owner, t.repo, req.Tag)
	if err != nil {
		return rel, false, fmt.Errorf("read tag: %w", err)
	}
	// Publishing the draft would silently release the old commit of a tag that exists.
	if at != "" && at != req.SHA {
		return rel, false, fmt.Errorf("the tag already points at another commit (%s), choose a new tag", shortSHA(at))
	}
	rel, found, err := c.ReleaseByTag(ctx, t.instanceURL, t.token, t.owner, t.repo, req.Tag)
	if err != nil {
		return rel, false, fmt.Errorf("look up release: %w", err)
	}
	if found {
		return rel, false, nil
	}
	notes := req.Notes
	if notes == "" {
		if notes, err = releaseNotes(ctx, c, t, req, log); err != nil {
			return rel, false, err
		}
	}
	name := req.Name
	if name == "" {
		name = req.Tag
	}
	rel, err = c.CreateDraftRelease(ctx, t.instanceURL, t.token, t.owner, t.repo, githubapp.DraftReleaseRequest{
		TagName: req.Tag, TargetCommitish: req.SHA, Name: name, Body: notes, Prerelease: req.Prerelease,
	})
	if err != nil {
		return rel, false, fmt.Errorf("create draft release: %w", err)
	}
	return rel, true, nil
}

func releaseNotes(ctx context.Context, c githubReleaser, t releaseTarget, req pipeline.ReleaseRequest, log func(string)) (string, error) {
	prev, found, err := c.LatestRelease(ctx, t.instanceURL, t.token, t.owner, t.repo)
	if err != nil {
		return "", fmt.Errorf("look up the previous release: %w", err)
	}
	if !found || prev.TagName == req.Tag {
		return "First release.", nil
	}
	commits, total, found, err := c.CommitsBetween(ctx, t.instanceURL, t.token, t.owner, t.repo, prev.TagName, req.SHA)
	if err != nil {
		return "", fmt.Errorf("list commits since %s: %w", prev.TagName, err)
	}
	if !found {
		log("could not compare with " + prev.TagName + ", the notes list no commits")
		return "", nil
	}
	log(fmt.Sprintf("notes from %d commits since %s", total, prev.TagName))
	return formatReleaseNotes(prev.TagName, commits, total), nil
}

var releaseSubjectRe = lazyre.New(`^([a-z]+)(\([^)]*\))?(!)?:\s+(.+)$`)

// releaseMarkup breaks mentions and markup in commit subjects: anyone who can commit writes them,
// and a release mails the people it mentions.
var releaseMarkup = strings.NewReplacer("@", "@\u200b", "<", "&lt;", "[", `\[`, "`", "'")

// formatReleaseNotes groups commits by their conventional commit type, newest first.
func formatReleaseNotes(since string, commits []githubapp.ReleaseCommit, total int) string {
	titles := []string{"Breaking changes", "Features", "Fixes", "Other changes"}
	groups := map[string][]string{}
	for i := len(commits) - 1; i >= 0; i-- {
		c := commits[i]
		subject, _, _ := strings.Cut(strings.TrimSpace(c.Message), "\n")
		if c.Merge || subject == "" {
			continue
		}
		title := "Other changes"
		if m := releaseSubjectRe.FindStringSubmatch(subject); m != nil {
			subject = m[4]
			switch {
			case m[3] != "":
				title = "Breaking changes"
			case m[1] == "feat":
				title = "Features"
			case m[1] == "fix":
				title = "Fixes"
			}
		}
		groups[title] = append(groups[title], "- "+releaseMarkup.Replace(subject)+" ("+shortSHA(c.SHA)+")")
	}
	var b strings.Builder
	for _, title := range titles {
		if lines := groups[title]; len(lines) > 0 {
			b.WriteString("## " + title + "\n\n" + strings.Join(lines, "\n") + "\n\n")
		}
	}
	if more := total - len(commits); more > 0 {
		fmt.Fprintf(&b, "%d more commits are not listed.\n\n", more)
	}
	b.WriteString("Changes since " + since + ".")
	return b.String()
}

// auditGitRelease records the draft under the pipeline: a run started by an event has no caller.
func (rt *Router) auditGitRelease(ctx context.Context, req pipeline.ReleaseRequest, repo string) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		return
	}
	detail, _ := json.Marshal(map[string]any{"app": req.App, "repo": repo, "tag": req.Tag, "commit_sha": req.SHA, "draft": true})
	if err := rt.auditLog.SaveAuditEntry(ctx, store.AuditEntry{
		ID: id, ActorType: appEventActorSystem, ActorName: "pipeline", Ability: AbilityWriteSensitive, Method: http.MethodPost,
		Path: "/api/v1/apps/" + req.App + "/pipelines", StatusCode: http.StatusOK, CreatedAt: store.FormatAuditTime(time.Now()),
		Action: "git.release", Detail: string(detail),
	}); err != nil {
		rt.logger.Warn("api: release audit failed", slog.String("app", req.App), slog.String("error", err.Error()))
	}
}
