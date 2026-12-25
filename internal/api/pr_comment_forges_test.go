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
	"time"

	"github.com/glincker/levelrail/internal/bitbucketapp"
	"github.com/glincker/levelrail/internal/giteaapp"
	"github.com/glincker/levelrail/internal/gitlabapp"
)

// forgeStub answers a forge's API in process and records the replies.
type forgeStub struct {
	routes  map[string]string // "METHOD path" -> JSON body
	replies []string
}

func (s *forgeStub) RoundTrip(r *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	body, ok := s.routes[r.Method+" "+r.URL.EscapedPath()]
	switch {
	case r.Method == http.MethodPost && (strings.HasSuffix(r.URL.Path, "/comments") || strings.HasSuffix(r.URL.Path, "/notes")):
		var in struct {
			Body    string `json:"body"`
			Content struct {
				Raw string `json:"raw"`
			} `json:"content"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		s.replies = append(s.replies, in.Body+in.Content.Raw)
		rec.WriteHeader(http.StatusCreated)
		_, _ = rec.WriteString(`{"id":1}`)
	case ok:
		_, _ = rec.WriteString(body)
	default:
		rec.WriteHeader(http.StatusNotFound)
	}
	return rec.Result(), nil
}

const (
	gitlabAPI = "GET /api/v4/projects/org%2Fweb"
	giteaAPI  = "GET /api/v1/repos/org/web"
)

func gitlabNote(edit func(user, attrs map[string]any)) []byte {
	user := map[string]any{"id": 5, "username": "jo_doe"}
	attrs := map[string]any{"id": 900, "note": "/levelrail redeploy", "noteable_type": "MergeRequest", "author_id": 5, "action": "create"}
	if edit != nil {
		edit(user, attrs)
	}
	b, _ := json.Marshal(map[string]any{"object_kind": "note", "user": user, "object_attributes": attrs,
		"project": map[string]any{"path_with_namespace": "org/web"}, "merge_request": map[string]any{"iid": 7}})
	return b
}

func giteaComment(edit func(p, user map[string]any)) []byte {
	user := map[string]any{"id": 5, "login": "jo_doe"}
	p := map[string]any{"action": "created", "is_pull": true, "issue": map[string]any{"number": 7},
		"comment": map[string]any{"id": 900, "body": "/levelrail redeploy", "user": user},
		"sender":  map[string]any{"id": 5}, "repository": map[string]any{"full_name": "org/web"}}
	if edit != nil {
		edit(p, user)
	}
	b, _ := json.Marshal(p)
	return b
}

func TestPRComment_GitLabAndGitea(t *testing.T) {
	gitlabRoutes := func(member, mr string) map[string]string {
		return map[string]string{gitlabAPI + "/members/all/5": member, gitlabAPI + "/merge_requests/7": mr, "GET /api/v4/projects/2": `{"id":2,"path_with_namespace":"fork/web"}`}
	}
	giteaRoutes := func(perm, headRepo string) map[string]string {
		return map[string]string{giteaAPI + "/collaborators/jo_doe/permission": perm,
			giteaAPI + "/pulls/7": fmt.Sprintf(`{"number":7,"state":"open","head":{"ref":"x","sha":"sha1","repo":%s},"base":{"ref":"main","repo":{"full_name":"org/web"}}}`, headRepo)}
	}
	const (
		dev     = `{"id":5,"username":"jo_doe","state":"active","access_level":30}`
		ownMR   = `{"iid":7,"state":"opened","source_branch":"x","target_branch":"main","sha":"sha1","source_project_id":1,"target_project_id":1}`
		forkMR  = `{"iid":7,"state":"opened","source_branch":"x","target_branch":"main","sha":"sha1","source_project_id":2,"target_project_id":1}`
		writer  = `{"permission":"write","user":{"id":5,"login":"jo_doe"}}`
		ownRepo = `{"full_name":"org/web"}`
	)
	tests := []struct {
		name, provider string
		routes         map[string]string
		body           []byte
		badSecret      bool
		wantStatus     int
		wantRun        bool
		wantReply      string
	}{
		{name: "gitlab developer runs", provider: gitProviderGitLab, routes: gitlabRoutes(dev, ownMR), body: gitlabNote(nil), wantStatus: 202, wantRun: true, wantReply: "requested by `jo_doe`"},
		{name: "gitlab wrong token", provider: gitProviderGitLab, routes: gitlabRoutes(dev, ownMR), body: gitlabNote(nil), badSecret: true, wantStatus: 401},
		{name: "gitlab reporter refused", provider: gitProviderGitLab, routes: gitlabRoutes(strings.Replace(dev, "30", "20", 1), ownMR), body: gitlabNote(nil), wantStatus: 202},
		{name: "gitlab blocked member refused", provider: gitProviderGitLab, routes: gitlabRoutes(strings.Replace(dev, "active", "blocked", 1), ownMR), body: gitlabNote(nil), wantStatus: 202},
		{name: "gitlab non member refused", provider: gitProviderGitLab, body: gitlabNote(nil), wantStatus: 202},
		{name: "gitlab other account refused", provider: gitProviderGitLab, routes: gitlabRoutes(strings.Replace(dev, "jo_doe", "eve", 1), ownMR), body: gitlabNote(nil), wantStatus: 202},
		{name: "gitlab fork refused", provider: gitProviderGitLab, routes: gitlabRoutes(dev, forkMR), body: gitlabNote(nil), wantStatus: 202, wantReply: "forks"},
		{name: "gitlab edit of another author ignored", provider: gitProviderGitLab, routes: gitlabRoutes(dev, ownMR), body: gitlabNote(func(_, a map[string]any) { a["author_id"] = 6 }), wantStatus: 200},
		{name: "gitlab update ignored", provider: gitProviderGitLab, routes: gitlabRoutes(dev, ownMR), body: gitlabNote(func(_, a map[string]any) { a["action"] = "update" }), wantStatus: 200},
		{name: "gitlab token bot ignored", provider: gitProviderGitLab, routes: gitlabRoutes(dev, ownMR), body: gitlabNote(func(u, _ map[string]any) { u["username"] = "project_1_bot_ab" }), wantStatus: 200},
		{name: "gitea writer runs", provider: gitProviderGitea, routes: giteaRoutes(writer, ownRepo), body: giteaComment(nil), wantStatus: 202, wantRun: true, wantReply: "requested by `jo_doe`"},
		{name: "gitea wrong signature", provider: gitProviderGitea, routes: giteaRoutes(writer, ownRepo), body: giteaComment(nil), badSecret: true, wantStatus: 401},
		{name: "gitea reader refused", provider: gitProviderGitea, routes: giteaRoutes(strings.Replace(writer, "write", "read", 1), ownRepo), body: giteaComment(nil), wantStatus: 202},
		{name: "gitea lookup failure refused", provider: gitProviderGitea, body: giteaComment(nil), wantStatus: 202},
		{name: "gitea other account refused", provider: gitProviderGitea, routes: giteaRoutes(strings.Replace(writer, `"id":5`, `"id":6`, 1), ownRepo), body: giteaComment(nil), wantStatus: 202},
		{name: "gitea deleted fork refused", provider: gitProviderGitea, routes: giteaRoutes(writer, "null"), body: giteaComment(nil), wantStatus: 202, wantReply: "forks"},
		{name: "gitea agit pull request refused", provider: gitProviderGitea, routes: map[string]string{giteaAPI + "/collaborators/jo_doe/permission": writer,
			giteaAPI + "/pulls/7": strings.Replace(giteaRoutes(writer, ownRepo)[giteaAPI+"/pulls/7"], `"ref":"x"`, `"ref":"refs/pull/7/head"`, 1)}, body: giteaComment(nil), wantStatus: 202, wantReply: "forks"},
		{name: "gitea edit ignored", provider: gitProviderGitea, routes: giteaRoutes(writer, ownRepo), body: giteaComment(func(p, _ map[string]any) { p["action"] = "edited" }), wantStatus: 200},
		{name: "gitea other repository ignored", provider: gitProviderGitea, routes: giteaRoutes(writer, ownRepo), body: giteaComment(func(p, _ map[string]any) { p["repository"] = map[string]any{"full_name": "org/other"} }), wantStatus: 200},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stub := &forgeStub{routes: tt.routes}
			rt, db := newGitConnTestRouter(t, authorizedConnSecrets(t, tt.provider), WithGitSourceSecrets(newFakeGitSourceSecrets()), WithPRCommentCommands(testPRCommentConfig()))
			rt.prCommands.run = func(f func()) { f() }
			cookie := loginTestSession(t, rt, db)
			host := "git.example.com"
			if tt.provider == gitProviderGitLab {
				host = "gitlab.example.com"
				seedGitLabAppConnection(t, db)
				rt.gitlabAppClient = &gitlabapp.Client{HTTP: &http.Client{Transport: stub}}
			} else {
				seedGiteaAppConnection(t, db)
				rt.giteaAppClient = &giteaapp.Client{HTTP: &http.Client{Transport: stub}}
			}
			seedApp(t, db, "web")
			secret := connectGitSource(t, rt, cookie, `{"repo_url":"https://`+host+`/org/web.git","branch":"main"}`).WebhookSecret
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
			if tt.provider == gitProviderGitLab {
				req.Header.Set("X-Gitlab-Event", "Note Hook")
				req.Header.Set("X-Gitlab-Token", secret)
			} else {
				// Gitea sends the GitHub compatible header next to its own.
				req.Header.Set("X-GitHub-Event", "issue_comment")
				req.Header.Set("X-Gitea-Event-Type", "pull_request_comment")
				req.Header.Set("X-Hub-Signature-256", sign([]byte(secret), tt.body))
			}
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
			if tt.wantRun {
				events, err := db.ListAppEvents(context.Background(), "web", nil, time.Time{}, nil, 10)
				if err != nil || !strings.Contains(fmt.Sprint(events), tt.provider+":jo_doe") {
					t.Errorf("no app event names %s:jo_doe: %v %v", tt.provider, events, err)
				}
			}
		})
	}
}

func TestPRComment_Bitbucket(t *testing.T) {
	const (
		uuid    = "{d301aafa-d676-4ee0-88be-962be7417567}"
		permAPI = "GET /2.0/workspaces/org/permissions/repositories/web"
		prAPI   = "GET /2.0/repositories/org/web/pullrequests/7"
		ownRepo = `{"full_name":"org/web"}`
	)
	routes := func(perm, account, headRepo string) map[string]string {
		return map[string]string{
			permAPI: fmt.Sprintf(`{"values":[{"permission":%q,"user":{"uuid":%q}}]}`, perm, account),
			prAPI:   fmt.Sprintf(`{"id":7,"state":"OPEN","source":{"branch":{"name":"x"},"commit":{"hash":"sha1"},"repository":%s},"destination":{"branch":{"name":"main"},"repository":{"full_name":"org/web"}}}`, headRepo),
		}
	}
	comment := func(repo string) []byte {
		user := map[string]any{"uuid": uuid, "type": "user", "nickname": "jo_doe"}
		b, _ := json.Marshal(map[string]any{"actor": user, "repository": map[string]any{"full_name": repo}, "pullrequest": map[string]any{"id": 7},
			"comment": map[string]any{"id": 900, "content": map[string]any{"raw": "/levelrail redeploy"}, "user": user}})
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
		{name: "writer runs", routes: routes("write", uuid, ownRepo), body: comment("org/web"), wantStatus: 202, wantRun: true, wantReply: "requested by `jo_doe`"},
		{name: "wrong signature", routes: routes("write", uuid, ownRepo), body: comment("org/web"), badSecret: true, wantStatus: 401},
		{name: "reader refused", routes: routes("read", uuid, ownRepo), body: comment("org/web"), wantStatus: 202},
		{name: "other account refused", routes: routes("admin", "{other}", ownRepo), body: comment("org/web"), wantStatus: 202},
		{name: "lookup failure refused", body: comment("org/web"), wantStatus: 202},
		{name: "deleted fork refused", routes: routes("write", uuid, "null"), body: comment("org/web"), wantStatus: 202, wantReply: "forks"},
		{name: "other repository ignored", routes: routes("write", uuid, ownRepo), body: comment("org/other"), wantStatus: 200},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stub := &forgeStub{routes: tt.routes}
			rt, db := newGitConnTestRouter(t, authorizedBitbucketSecrets(t), WithGitSourceSecrets(newFakeGitSourceSecrets()), WithPRCommentCommands(testPRCommentConfig()))
			rt.prCommands.run = func(f func()) { f() }
			cookie := loginTestSession(t, rt, db)
			seedBitbucketAppConnection(t, db)
			rt.bitbucketAppClient = &bitbucketapp.Client{HTTP: &http.Client{Transport: stub}}
			seedApp(t, db, "web")
			secret := connectGitSource(t, rt, cookie, `{"repo_url":"https://bitbucket.org/org/web.git","branch":"main"}`).WebhookSecret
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
			req.Header.Set("X-Event-Key", "pullrequest:comment_created")
			req.Header.Set("X-Hub-Signature", sign([]byte(secret), tt.body))
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, req)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d, body = %s", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if ran := len(builder.calls) == 1; ran != tt.wantRun {
				t.Errorf("builds = %d, want run = %v, replies = %q", len(builder.calls), tt.wantRun, stub.replies)
			}
			if tt.wantReply == "" && len(stub.replies) != 0 {
				t.Errorf("replies = %q, want none", stub.replies)
			}
			if tt.wantReply != "" && !strings.Contains(strings.Join(stub.replies, ""), tt.wantReply) {
				t.Errorf("replies = %q, want one with %q", stub.replies, tt.wantReply)
			}
		})
	}
}
