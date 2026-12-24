package webhook

import (
	"encoding/json"
	"fmt"
	"time"
)

// bitbucketEventKeyHeader is the header Bitbucket sets on every webhook
// delivery naming the event; "repo:push" is the one this package acts
// on, the same event GitHub's "push" and GitLab's "Push Hook"
// X-Gitlab-Event send, just under Bitbucket's own header/value scheme
// rather than a shared body field.
const bitbucketEventKeyHeader = "repo:push"

// bitbucketPushPayload is the subset of Bitbucket's repo:push webhook
// payload this package needs
// (https://support.atlassian.com/bitbucket-cloud/docs/event-payloads/#Push).
// Structurally unrelated to GitHub's and GitLab's shared ref/after
// fields (ParsePushEvent's own doc comment): Bitbucket nests one entry
// per updated ref under push.changes, each carrying a bare ref name plus
// its type (not a refs/heads/-prefixed ref) and the new head commit's hash, not
// "after". New is a pointer: a branch-delete change reports New as
// null, which this package must recognize rather than panic on.
type bitbucketPushPayload struct {
	Repository struct {
		FullName string `json:"full_name"`
		Links    struct {
			HTML struct {
				Href string `json:"href"`
			} `json:"html"`
		} `json:"links"`
	} `json:"repository"`
	Push struct {
		Changes []bitbucketPushChange `json:"changes"`
	} `json:"push"`
}

type bitbucketPushChange struct {
	New *bitbucketPushRef `json:"new"`
	Old *bitbucketPushRef `json:"old"`
	// Forced is true for a non fast-forward push.
	Forced bool `json:"forced"`
}

type bitbucketPushRef struct {
	Name   string              `json:"name"`
	Type   string              `json:"type"`
	Target bitbucketPushTarget `json:"target"`
}

type bitbucketPushTarget struct {
	Hash string `json:"hash"`
	Date string `json:"date"`
}

// bitbucketTagType is the ref type Bitbucket Cloud gives a tag; anything else
// (branch, or no type at all) is a branch.
const bitbucketTagType = "tag"

func (r *bitbucketPushRef) fullRef() string {
	if r.Type == bitbucketTagType {
		return "refs/tags/" + r.Name
	}
	return "refs/heads/" + r.Name
}

// ParseBitbucketPushEvent decodes a repo:push payload into the PushEvent shape
// the other forges produce, with a full refs/heads/ or refs/tags/ ref. The first
// updated branch wins and the newest tag rides along in TagPush, or is the event
// itself when no branch moved. A delivery of only deletes yields a Deleted event.
func ParseBitbucketPushEvent(body []byte) (PushEvent, error) {
	var payload bitbucketPushPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		return PushEvent{}, fmt.Errorf("webhook: malformed bitbucket payload: %w", err)
	}
	var names, urls []string
	if n := payload.Repository.FullName; n != "" {
		names = []string{n}
	}
	if u := payload.Repository.Links.HTML.Href; u != "" {
		urls = []string{u}
	}
	var branch, tag, deleted *PushEvent
	for _, change := range payload.Push.Changes {
		if change.New == nil {
			if deleted == nil && change.Old != nil && change.Old.Name != "" {
				deleted = &PushEvent{Ref: change.Old.fullRef(), Before: change.Old.Target.Hash, Deleted: true, RepoNames: names, RepoURLs: urls}
			}
			continue
		}
		if change.New.Name == "" || change.New.Target.Hash == "" {
			continue
		}
		ev := &PushEvent{Ref: change.New.fullRef(), After: change.New.Target.Hash, Forced: change.Forced, RepoNames: names, RepoURLs: urls}
		if change.Old != nil {
			ev.Before = change.Old.Target.Hash
		}
		if t, err := time.Parse(time.RFC3339, change.New.Target.Date); err == nil {
			ev.HeadCommitAt = t
		}
		switch {
		case change.New.Type == bitbucketTagType:
			if tag == nil || !ev.HeadCommitAt.Before(tag.HeadCommitAt) {
				tag = ev
			}
		case branch == nil:
			branch = ev
		}
	}
	if branch == nil && tag == nil && deleted != nil {
		return *deleted, nil
	}
	return joinBranchAndTag(branch, tag)
}

// joinBranchAndTag folds the refs of one batched delivery into a single event.
func joinBranchAndTag(branch, tag *PushEvent) (PushEvent, error) {
	switch {
	case branch != nil:
		branch.TagPush = tag
		return *branch, nil
	case tag != nil:
		return *tag, nil
	}
	return PushEvent{}, ErrPushEventFieldsMissing
}

// ParsePushEventForProvider dispatches to ParseBitbucketPushEvent when
// eventKeyHeader (the request's own X-Event-Key value) is Bitbucket's
// "repo:push", or ParsePushEvent otherwise: GitHub sends no such header
// (X-GitHub-Event instead, a different name this function deliberately
// never reads, so a GitHub delivery always falls through to the default
// case) and GitLab's own X-Gitlab-Event value ("Push Hook") never
// matches "repo:push" either. Centralizing the branch here, rather than
// in internal/api's own handler, keeps every provider's payload shape
// knowledge inside this package, the same "this package owns
// verified signature/payload logic" boundary handleGitPushWebhook's own
// doc comment already establishes.
func ParsePushEventForProvider(body []byte, eventKeyHeader string) (PushEvent, error) {
	switch eventKeyHeader {
	case bitbucketEventKeyHeader:
		return ParseBitbucketPushEvent(body)
	case bitbucketServerRefsChanged:
		return ParseBitbucketServerPushEvent(body)
	}
	return ParsePushEvent(body)
}
