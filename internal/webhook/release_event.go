package webhook

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// Forges whose release payloads differ from GitHub's.
const (
	ForgeGitLab = "gitlab"
	ForgeGitea  = "gitea"
)

const (
	gitLabReleaseHook = "Release Hook"
)

// ForgeProvider names GitLab or Gitea (Forgejo included) from a delivery's headers.
// Gitea also sends X-GitHub-Event, so this must be asked before any GitHub check.
func ForgeProvider(header http.Header) string {
	// ref: 4326bd4b485a
	if header.Get(HeaderGitLabEvent) != "" {
		return ForgeGitLab
	}
	if header.Get(HeaderGiteaEventType) != "" || header.Get(headerForgejoEventType) != "" {
		return ForgeGitea
	}
	return ""
}

// IsForgeReleaseEvent reports whether a GitLab or Gitea delivery is a release event.
func IsForgeReleaseEvent(header http.Header) bool {
	switch ForgeProvider(header) {
	case ForgeGitLab:
		return header.Get(HeaderGitLabEvent) == gitLabReleaseHook
	case ForgeGitea:
		return header.Get(HeaderGiteaEventType) == "release" || header.Get(headerForgejoEventType) == "release"
	}
	return false
}

// ReleaseEvent is a GitLab or Gitea release delivery.
type ReleaseEvent struct {
	Tag string
	// CommitSHA is empty when the payload names no commit (Gitea).
	CommitSHA string
	RepoNames []string
	RepoURLs  []string
	// Skip says why this delivery publishes nothing, or is empty.
	Skip string
}

// GitLab schedules an "upcoming release" by dating it after its creation; both times are GitLab's clock.
const upcomingReleaseSlack = time.Minute

func parseGitLabTime(s string) (time.Time, bool) {
	for _, layout := range []string{"2006-01-02 15:04:05 MST", "2006-01-02 15:04:05 -0700", time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// ParseForgeReleaseEvent decodes a GitLab or Gitea release payload.
func ParseForgeReleaseEvent(body []byte, forge string) (ReleaseEvent, error) {
	var p struct {
		Action     string `json:"action"`
		Tag        string `json:"tag"`
		CreatedAt  string `json:"created_at"`
		ReleasedAt string `json:"released_at"`
		Commit     struct {
			ID string `json:"id"`
		} `json:"commit"`
		Project struct {
			PathWithNamespace string `json:"path_with_namespace"`
			GitHTTPURL        string `json:"git_http_url"`
		} `json:"project"`
		Release struct {
			TagName    string `json:"tag_name"`
			Draft      bool   `json:"draft"`
			Prerelease bool   `json:"prerelease"`
		} `json:"release"`
		Repository struct {
			FullName string `json:"full_name"`
			CloneURL string `json:"clone_url"`
		} `json:"repository"`
	}
	if err := json.Unmarshal(body, &p); err != nil {
		return ReleaseEvent{}, fmt.Errorf("webhook: malformed release payload: %w", err)
	}
	if p.Action == "" {
		return ReleaseEvent{}, errors.New("webhook: release payload missing action")
	}
	var ev ReleaseEvent
	published := "published"
	switch forge {
	case ForgeGitLab:
		published = "create"
		ev.Tag, ev.CommitSHA = p.Tag, p.Commit.ID
		ev.RepoNames = nonEmpty(p.Project.PathWithNamespace)
		ev.RepoURLs = nonEmpty(p.Project.GitHTTPURL)
		created, okCreated := parseGitLabTime(p.CreatedAt)
		released, okReleased := parseGitLabTime(p.ReleasedAt)
		if okCreated && okReleased && released.After(created.Add(upcomingReleaseSlack)) {
			ev.Skip = "this is an upcoming release, which does not deploy (GitLab sends no event when its date arrives)"
		}
	case ForgeGitea:
		ev.Tag = p.Release.TagName
		ev.RepoNames = nonEmpty(p.Repository.FullName)
		ev.RepoURLs = nonEmpty(p.Repository.CloneURL)
		switch {
		case p.Release.Draft:
			ev.Skip = "draft releases do not deploy"
		case p.Release.Prerelease:
			ev.Skip = "prereleases do not deploy"
		}
	default:
		return ReleaseEvent{}, fmt.Errorf("webhook: no release parser for forge %q", forge)
	}
	if p.Action != published {
		ev.Skip = fmt.Sprintf("release action %q, deploys trigger on %q only", p.Action, published)
	}
	if ev.Skip == "" && ev.Tag == "" {
		return ReleaseEvent{}, errors.New("webhook: release payload missing tag")
	}
	return ev, nil
}

func nonEmpty(s string) []string {
	if s == "" {
		return nil
	}
	return []string{s}
}
