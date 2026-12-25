package webhook

import (
	"errors"
	"net/http"
	"testing"
)

func TestIsIssueCommentEvent(t *testing.T) {
	tests := []struct {
		name   string
		header map[string]string
		want   bool
	}{
		{"github", map[string]string{HeaderGitHubEvent: "issue_comment"}, true},
		{"other github event", map[string]string{HeaderGitHubEvent: "push"}, false},
		{"gitea compat headers", map[string]string{HeaderGitHubEvent: "issue_comment", HeaderGiteaEventType: "issue_comment"}, false},
		{"gitlab", map[string]string{HeaderGitHubEvent: "issue_comment", HeaderGitLabEvent: "Note Hook"}, false},
		{"none", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := http.Header{}
			for k, v := range tt.header {
				h.Set(k, v)
			}
			if got := IsIssueCommentEvent(h); got != tt.want {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestParseIssueCommentEvent(t *testing.T) {
	ev, err := ParseIssueCommentEvent([]byte(`{"action":"created","issue":{"number":5,"pull_request":{"url":"x"}},"comment":{"id":99,"body":"/levelrail status","user":{"login":"octo","type":"User"},"performed_via_github_app":null},"sender":{"type":"User"},"repository":{"full_name":"acme/widgets"}}`))
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if ev.CommentID != 99 || ev.Number != 5 || !ev.IsPullRequest || ev.PerformedViaApp || ev.Commenter != "octo" || ev.RepoFullName != "acme/widgets" {
		t.Errorf("ev = %+v", ev)
	}

	ev, err = ParseIssueCommentEvent([]byte(`{"action":"created","issue":{"number":5},"comment":{"id":1,"body":"x","user":{"login":"a","type":"Bot"},"performed_via_github_app":{"id":3}},"sender":{"type":"Bot"},"repository":{"full_name":"a/b"}}`))
	if err != nil || ev.IsPullRequest || !ev.PerformedViaApp || ev.CommenterType != "Bot" {
		t.Errorf("ev = %+v err = %v", ev, err)
	}

	if _, err := ParseIssueCommentEvent([]byte(`{"action":"created"}`)); !errors.Is(err, ErrIssueCommentFieldsMissing) {
		t.Errorf("err = %v, want ErrIssueCommentFieldsMissing", err)
	}
	if _, err := ParseIssueCommentEvent([]byte(`nope`)); err == nil {
		t.Error("want a decode error")
	}
}

func TestBitbucketCommentEvent(t *testing.T) {
	const author = `{"uuid":"{a}","type":"user","nickname":"jo@doe](x)"}`
	body := func(actor, extra string) []byte {
		return []byte(`{"actor":` + actor + `,"repository":{"full_name":"org/web"},"pullrequest":{"id":7},"comment":{"id":900,"content":{"raw":"/levelrail status"},"user":` + author + extra + `}}`)
	}
	header := http.Header{}
	header.Set(HeaderBitbucketEventKey, "pullrequest:comment_created")
	if got := CommentProvider(header); got != CommentProviderBitbucket || IsPullRequestEvent(header) {
		t.Fatalf("provider = %q, pull request event = %v", got, IsPullRequestEvent(header))
	}
	header.Set(HeaderBitbucketEventKey, "pullrequest:comment_updated")
	if got := CommentProvider(header); got != "" {
		t.Errorf("updated comment provider = %q, want none", got)
	}

	ev, err := ParseCommentEvent(CommentProviderBitbucket, body(author, ""))
	if err != nil || ev.Action != "created" || !ev.IsPullRequest || ev.CommenterAccount != "{a}" || ev.Commenter != "jodoex" || ev.CommenterType != "" {
		t.Errorf("event = %+v, err = %v", ev, err)
	}
	for name, b := range map[string][]byte{
		"other actor": body(`{"uuid":"{b}"}`, ""),
		"deleted":     body(author, `,"deleted":true`),
	} {
		if ev, err := ParseCommentEvent(CommentProviderBitbucket, b); err != nil || ev.Action != "" {
			t.Errorf("%s: action = %q, err = %v", name, ev.Action, err)
		}
	}
	if ev, err := ParseCommentEvent(CommentProviderBitbucket, body(author, `,"inline":{"path":"a"}`)); err != nil || ev.IsPullRequest {
		t.Errorf("inline: %+v, err = %v", ev, err)
	}
	if _, err := ParseCommentEvent(CommentProviderBitbucket, []byte(`{"comment":{"id":1}}`)); err == nil {
		t.Error("want an error for a payload without a user")
	}
}
