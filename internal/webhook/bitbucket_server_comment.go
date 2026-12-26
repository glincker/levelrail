package webhook

import (
	"encoding/json"
	"strings"
)

// bitbucketServerCommentAdded is the X-Event-Key of a new Data Center pull request comment.
const bitbucketServerCommentAdded = "pr:comment:added"

// bitbucketServerUserNormal is the only user type a person has; anything else is a service account.
const bitbucketServerUserNormal = "NORMAL"

type bitbucketServerUser struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
}

type bitbucketServerCommentPayload struct {
	Actor       bitbucketServerUser `json:"actor"`
	PullRequest struct {
		ID    int `json:"id"`
		ToRef struct {
			Repository struct {
				Slug    string `json:"slug"`
				Project struct {
					Key string `json:"key"`
				} `json:"project"`
			} `json:"repository"`
		} `json:"toRef"`
	} `json:"pullRequest"`
	Comment struct {
		ID     int64               `json:"id"`
		Text   string              `json:"text"`
		Author bitbucketServerUser `json:"author"`
	} `json:"comment"`
}

func parseBitbucketServerCommentEvent(body []byte) (IssueCommentEvent, error) {
	// ref: 64d82757bc30
	var p bitbucketServerCommentPayload
	if err := json.Unmarshal(body, &p); err != nil {
		return IssueCommentEvent{}, err
	}
	c, repo := p.Comment, p.PullRequest.ToRef.Repository
	if c.ID <= 0 || c.Author.ID <= 0 || strings.TrimSpace(c.Author.Name) == "" || p.PullRequest.ID <= 0 || repo.Slug == "" || repo.Project.Key == "" {
		return IssueCommentEvent{}, ErrIssueCommentFieldsMissing
	}
	ev := IssueCommentEvent{
		Provider: CommentProviderBitbucketServer, CommentID: c.ID, Body: c.Text,
		Commenter: c.Author.Name, CommenterID: c.Author.ID, Number: p.PullRequest.ID,
		IsPullRequest: true, RepoFullName: repo.Project.Key + "/" + repo.Slug,
	}
	// Someone acting on another person's comment must not lend the author their trigger.
	if p.Actor.ID == c.Author.ID {
		ev.Action = "created"
	}
	if c.Author.Type != bitbucketServerUserNormal {
		ev.CommenterType = "Bot"
	}
	return ev, nil
}
