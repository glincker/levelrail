package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/bitbucketserver"
)

// serverCommentStub records Data Center replies, which carry "text", and defers lookups to forgeStub.
type serverCommentStub struct{ forgeStub }

func (s *serverCommentStub) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != http.MethodPost {
		return s.forgeStub.RoundTrip(r)
	}
	var in struct {
		Text string `json:"text"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	s.replies = append(s.replies, in.Text)
	rec := httptest.NewRecorder()
	rec.WriteHeader(http.StatusCreated)
	_, _ = rec.WriteString(`{"id":1}`)
	return rec.Result(), nil
}

func TestPRComment_BitbucketServer(t *testing.T) {
	const (
		usersAPI = "GET /rest/api/1.0/users"
		prAPI    = "GET /rest/api/1.0/projects/PROJ/repos/web/pull-requests/7"
		writer   = `{"isLastPage":true,"values":[{"id":5,"name":"jo_doe","active":true}]}`
		ownRepo  = `{"slug":"web","project":{"key":"PROJ"}}`
	)
	routes := func(users, headRepo string) map[string]string {
		return map[string]string{
			usersAPI: users,
			prAPI:    fmt.Sprintf(`{"id":7,"state":"OPEN","fromRef":{"displayId":"x","latestCommit":"sha1","repository":%s},"toRef":{"displayId":"main","repository":%s}}`, headRepo, ownRepo),
		}
	}
	comment := func(slug string) []byte {
		user := map[string]any{"id": 5, "name": "jo_doe", "type": "NORMAL"}
		b, _ := json.Marshal(map[string]any{"eventKey": "pr:comment:added", "actor": user,
			"pullRequest": map[string]any{"id": 7, "toRef": map[string]any{"repository": map[string]any{"slug": slug, "project": map[string]any{"key": "PROJ"}}}},
			"comment":     map[string]any{"id": 900, "text": "/levelrail redeploy", "author": user}})
		return b
	}
	tests := []struct {
		name       string
		routes     map[string]string
		body       []byte
		badSecret  bool
		wantStatus int
		wantRun    bool
		wantReply  string
	}{
		{name: "writer runs", routes: routes(writer, ownRepo), body: comment("web"), wantStatus: 202, wantRun: true, wantReply: "requested by `jo_doe`"},
		{name: "wrong signature", routes: routes(writer, ownRepo), body: comment("web"), badSecret: true, wantStatus: 401},
		{name: "read access refused", routes: routes(`{"isLastPage":true,"values":[]}`, ownRepo), body: comment("web"), wantStatus: 202},
		{name: "unknown user refused", routes: routes(strings.Replace(writer, `"id":5`, `"id":6`, 1), ownRepo), body: comment("web"), wantStatus: 202},
		{name: "lookup failure refused", body: comment("web"), wantStatus: 202},
		{name: "deleted fork refused", routes: routes(writer, "null"), body: comment("web"), wantStatus: 202, wantReply: "forks"},
		{name: "other repository ignored", routes: routes(writer, ownRepo), body: comment("other"), wantStatus: 200},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stub := &serverCommentStub{forgeStub{routes: tt.routes}}
			secrets := newFakeGitConnSecrets()
			rt, db := newGitConnTestRouter(t, secrets, WithGitSourceSecrets(newFakeGitSourceSecrets()), WithPRCommentCommands(testPRCommentConfig()))
			rt.prCommands.run = func(f func()) { f() }
			cookie := loginTestSession(t, rt, db)
			seedGitConn(t, db, secrets, gitProviderBitbucketServer, "bitbucket.corp", "jane", true)
			rt.bitbucketServerClient = &bitbucketserver.Client{HTTP: &http.Client{Transport: stub}}
			seedApp(t, db, "web")
			secret := connectGitSource(t, rt, cookie, `{"repo_url":"https://bitbucket.corp/scm/PROJ/web.git","branch":"main"}`).WebhookSecret
			if err := db.SetGitSourcePRCommentCommands(context.Background(), "web", true); err != nil {
				t.Fatal(err)
			}
			builder := &sequencedBuilder{db: db, tag: "levelrail/web:sha1"}
			rt.builder = builder
			rt.gitSourceFetch = newFakeGitSourceFetch(&[]fakeGitSourceFetchCall{}, t.TempDir(), new(bool), nil)
			rt.resolveBranchSHA = func(context.Context, string, string, string) (string, error) { return "sha1", nil }
			if tt.badSecret {
				secret = "wrong"
			}

			req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/github/web", bytes.NewReader(tt.body))
			req.Header.Set("X-Event-Key", "pr:comment:added")
			req.Header.Set("X-Hub-Signature", sign([]byte(secret), tt.body))
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, req)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d, body = %s", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if ran := len(builder.calls) == 1; ran != tt.wantRun {
				t.Errorf("builds = %d, want run = %v, replies = %q", len(builder.calls), tt.wantRun, stub.replies)
			}
			if (tt.wantReply == "") != (len(stub.replies) == 0) || !strings.Contains(strings.Join(stub.replies, ""), tt.wantReply) {
				t.Errorf("replies = %q, want one with %q", stub.replies, tt.wantReply)
			}
		})
	}
}
