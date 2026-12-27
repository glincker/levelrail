package webhook

import (
	"net/http"
	"testing"
)

func TestCommentEvent_BitbucketServer(t *testing.T) {
	h := http.Header{}
	h.Set(HeaderBitbucketEventKey, "pr:comment:added")
	if got := CommentProvider(h); got != CommentProviderBitbucketServer {
		t.Fatalf("provider = %q", got)
	}
	if IsPullRequestEvent(h) {
		t.Fatal("a comment must not be read as a pull request event")
	}
	h.Set(HeaderGitHubEvent, "issue_comment")
	if got := CommentProvider(h); got != "" {
		t.Fatalf("mixed headers: provider = %q", got)
	}

	const to = `"toRef":{"repository":{"slug":"web","project":{"key":"ORG"}}}`
	tests := []struct {
		name, body          string
		wantAction, wantTyp string
		wantErr             bool
	}{
		{name: "own comment", body: `{"actor":{"id":5},"pullRequest":{"id":7,` + to + `},"comment":{"id":9,"text":"/levelrail status","author":{"id":5,"name":"jo","type":"NORMAL"}}}`, wantAction: "created"},
		{name: "other actor", body: `{"actor":{"id":6},"pullRequest":{"id":7,` + to + `},"comment":{"id":9,"author":{"id":5,"name":"jo","type":"NORMAL"}}}`},
		{name: "service account", body: `{"actor":{"id":5},"pullRequest":{"id":7,` + to + `},"comment":{"id":9,"author":{"id":5,"name":"ci","type":"SERVICE"}}}`, wantAction: "created", wantTyp: "Bot"},
		{name: "no author", body: `{"pullRequest":{"id":7,` + to + `},"comment":{"id":9}}`, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ev, err := ParseCommentEvent(CommentProviderBitbucketServer, []byte(tt.body))
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v", err)
			}
			if err == nil && (ev.Action != tt.wantAction || ev.CommenterType != tt.wantTyp || ev.RepoFullName != "ORG/web" || ev.Number != 7) {
				t.Errorf("event = %+v", ev)
			}
		})
	}
}
