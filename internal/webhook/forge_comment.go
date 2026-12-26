package webhook

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
)

// Comment providers, as stored in IssueCommentEvent.Provider.
const (
	CommentProviderGitHub = "github"
	CommentProviderGitLab = "gitlab"
	CommentProviderGitea  = "gitea"
	// CommentProviderBitbucket is Bitbucket Cloud only.
	CommentProviderBitbucket = "bitbucket"
	// CommentProviderBitbucketServer is Bitbucket Server and Data Center.
	CommentProviderBitbucketServer = "bitbucket_server"
)

const (
	gitlabNoteEvent         = "Note Hook"
	giteaPRCommentEventType = "pull_request_comment"
	bitbucketCommentCreated = "pullrequest:comment_created"
	headerForgejoEventType  = "X-Forgejo-Event-Type"
)

// GitLab marks access token and service account users only by their reserved names.
var gitlabBotLogin = regexp.MustCompile(`^(?:(?:project|group)_[0-9]+_bot|service_account_)`)

// CommentProvider names the forge that sent a pull request comment delivery,
// or "" when header is anything else. Headers of two forges match neither.
func CommentProvider(header http.Header) string {
	if IsIssueCommentEvent(header) {
		return CommentProviderGitHub
	}
	if key := header.Get(HeaderBitbucketEventKey); key != "" {
		if header.Get(HeaderGitHubEvent) != "" || header.Get(HeaderGitLabEvent) != "" || header.Get(HeaderGiteaEventType) != "" {
			return ""
		}
		switch key {
		case bitbucketCommentCreated:
			return CommentProviderBitbucket
		case bitbucketServerCommentAdded:
			return CommentProviderBitbucketServer
		}
		return ""
	}
	gitea := header.Get(HeaderGiteaEventType)
	if gitea == "" {
		gitea = header.Get(headerForgejoEventType)
	}
	gitlab := header.Get(HeaderGitLabEvent)
	switch {
	case gitlab == gitlabNoteEvent && gitea == "" && header.Get(HeaderGitHubEvent) == "":
		return CommentProviderGitLab
	case gitea == giteaPRCommentEventType && gitlab == "":
		return CommentProviderGitea
	}
	return ""
}

// ParseCommentEvent decodes a comment payload of the given provider.
func ParseCommentEvent(provider string, body []byte) (IssueCommentEvent, error) {
	switch provider {
	case CommentProviderGitLab:
		return parseGitLabNoteEvent(body)
	case CommentProviderGitea:
		return parseGiteaCommentEvent(body)
	case CommentProviderBitbucket:
		return parseBitbucketCommentEvent(body)
	case CommentProviderBitbucketServer:
		return parseBitbucketServerCommentEvent(body)
	}
	ev, err := ParseIssueCommentEvent(body)
	ev.Provider = CommentProviderGitHub
	return ev, err
}

type gitlabNotePayload struct {
	User struct {
		ID       int64  `json:"id"`
		Username string `json:"username"`
	} `json:"user"`
	Project struct {
		PathWithNamespace string `json:"path_with_namespace"`
	} `json:"project"`
	ObjectAttributes struct {
		ID           int64  `json:"id"`
		Note         string `json:"note"`
		NoteableType string `json:"noteable_type"`
		Type         string `json:"type"`
		AuthorID     int64  `json:"author_id"`
		System       bool   `json:"system"`
		Action       string `json:"action"`
		CreatedAt    string `json:"created_at"`
		UpdatedAt    string `json:"updated_at"`
	} `json:"object_attributes"`
	MergeRequest struct {
		IID int `json:"iid"`
	} `json:"merge_request"`
}

func parseGitLabNoteEvent(body []byte) (IssueCommentEvent, error) {
	var p gitlabNotePayload
	if err := json.Unmarshal(body, &p); err != nil {
		return IssueCommentEvent{}, err
	}
	n := p.ObjectAttributes
	ev := IssueCommentEvent{
		Provider: CommentProviderGitLab, CommentID: n.ID, Body: n.Note,
		Commenter: p.User.Username, CommenterID: p.User.ID, Number: p.MergeRequest.IID,
		// Diff notes are review comments, which GitHub commands do not read either.
		IsPullRequest: n.NoteableType == "MergeRequest" && n.Type != "DiffNote" && !n.System,
		RepoFullName:  p.Project.PathWithNamespace,
	}
	if n.ID <= 0 || p.User.ID <= 0 || p.User.Username == "" || p.Project.PathWithNamespace == "" {
		return IssueCommentEvent{}, ErrIssueCommentFieldsMissing
	}
	if ev.IsPullRequest && ev.Number <= 0 {
		return IssueCommentEvent{}, ErrIssueCommentFieldsMissing
	}
	// Older GitLab sends no action, so an untouched note is the only proof of a new one.
	// user is whoever acted: a maintainer editing someone's note must not lend it their rights.
	if (n.Action == "create" || (n.Action == "" && n.CreatedAt != "" && n.CreatedAt == n.UpdatedAt)) && n.AuthorID == p.User.ID {
		ev.Action = "created"
	}
	if gitlabBotLogin.MatchString(p.User.Username) {
		ev.CommenterType = "Bot"
	}
	return ev, nil
}

type giteaCommentPayload struct {
	Action string `json:"action"`
	IsPull bool   `json:"is_pull"`
	Issue  struct {
		Number      int             `json:"number"`
		PullRequest json.RawMessage `json:"pull_request"`
	} `json:"issue"`
	Comment struct {
		ID   int64  `json:"id"`
		Body string `json:"body"`
		User struct {
			ID    int64  `json:"id"`
			Login string `json:"login"`
		} `json:"user"`
	} `json:"comment"`
	Sender struct {
		ID int64 `json:"id"`
	} `json:"sender"`
	Repository struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
}

func parseGiteaCommentEvent(body []byte) (IssueCommentEvent, error) {
	var p giteaCommentPayload
	if err := json.Unmarshal(body, &p); err != nil {
		return IssueCommentEvent{}, err
	}
	if p.Action == "" || p.Issue.Number <= 0 || p.Comment.ID <= 0 || p.Comment.User.Login == "" || p.Repository.FullName == "" {
		return IssueCommentEvent{}, ErrIssueCommentFieldsMissing
	}
	ev := IssueCommentEvent{
		Provider: CommentProviderGitea, Action: p.Action, CommentID: p.Comment.ID, Body: p.Comment.Body,
		Commenter: p.Comment.User.Login, CommenterID: p.Comment.User.ID, Number: p.Issue.Number,
		IsPullRequest: p.IsPull || (len(p.Issue.PullRequest) > 0 && string(p.Issue.PullRequest) != "null"),
		RepoFullName:  p.Repository.FullName,
	}
	// Built-in accounts such as the Actions user have no positive id.
	if p.Comment.User.ID <= 0 || p.Sender.ID != p.Comment.User.ID {
		ev.CommenterType = "Bot"
	}
	return ev, nil
}

type bitbucketCommentAccount struct {
	UUID        string `json:"uuid"`
	Type        string `json:"type"`
	Nickname    string `json:"nickname"`
	DisplayName string `json:"display_name"`
}

type bitbucketCommentPayload struct {
	Actor      bitbucketCommentAccount `json:"actor"`
	Repository struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
	PullRequest struct {
		ID int `json:"id"`
	} `json:"pullrequest"`
	Comment struct {
		ID      int64 `json:"id"`
		Content struct {
			Raw string `json:"raw"`
		} `json:"content"`
		Inline  json.RawMessage         `json:"inline"`
		Deleted bool                    `json:"deleted"`
		User    bitbucketCommentAccount `json:"user"`
	} `json:"comment"`
}

// A nickname is free text and not unique, so it is only ever a display name.
var bitbucketNameUnsafe = regexp.MustCompile(`[^\p{L}\p{N}._ -]+`)

const bitbucketNameMax = 80

func bitbucketDisplayName(a bitbucketCommentAccount) string {
	for _, s := range []string{a.Nickname, a.DisplayName, a.UUID} {
		name := []rune(strings.TrimSpace(bitbucketNameUnsafe.ReplaceAllString(s, "")))
		if len(name) > 0 {
			return string(name[:min(len(name), bitbucketNameMax)])
		}
	}
	return ""
}

func parseBitbucketCommentEvent(body []byte) (IssueCommentEvent, error) {
	var p bitbucketCommentPayload
	if err := json.Unmarshal(body, &p); err != nil {
		return IssueCommentEvent{}, err
	}
	c := p.Comment
	if c.ID <= 0 || c.User.UUID == "" || p.PullRequest.ID <= 0 || p.Repository.FullName == "" {
		return IssueCommentEvent{}, ErrIssueCommentFieldsMissing
	}
	ev := IssueCommentEvent{
		Provider: CommentProviderBitbucket, CommentID: c.ID, Body: c.Content.Raw,
		Commenter: bitbucketDisplayName(c.User), CommenterAccount: c.User.UUID, Number: p.PullRequest.ID,
		// Inline comments are review comments, which GitHub commands do not read either.
		IsPullRequest: len(c.Inline) == 0 || string(c.Inline) == "null",
		RepoFullName:  p.Repository.FullName,
	}
	// An editor who is not the author must not lend the author their trigger.
	if !c.Deleted && p.Actor.UUID == c.User.UUID {
		ev.Action = "created"
	}
	if c.User.Type != "user" {
		ev.CommenterType = "Bot"
	}
	return ev, nil
}
