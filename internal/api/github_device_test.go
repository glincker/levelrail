package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/githubapp"
)

func TestGitHubQuickConnect_SignInListAndUseRepo(t *testing.T) {
	var hookAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reply := func(status int, body string) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		}
		switch {
		case r.URL.Path == "/login/device/code":
			reply(200, `{"device_code":"dev-secret","user_code":"AAAA-BBBB","verification_uri":"https://github.com/login/device","expires_in":900,"interval":1}`)
		case r.URL.Path == "/login/oauth/access_token":
			reply(200, `{"access_token":"ghu_access","refresh_token":"ghr_refresh","expires_in":28800}`)
		case strings.HasSuffix(r.URL.Path, "/user"):
			reply(200, `{"id":42,"login":"octo"}`)
		case strings.HasSuffix(r.URL.Path, "/user/installations"):
			reply(200, `{"total_count":1,"installations":[{"id":5,"account":{"login":"octo","type":"User"}}]}`)
		case strings.HasSuffix(r.URL.Path, "/user/installations/5/repositories"):
			reply(200, `{"total_count":1,"repositories":[{"name":"web","full_name":"octo/web","private":true,"default_branch":"main","owner":{"login":"octo"}}]}`)
		case strings.HasSuffix(r.URL.Path, "/repos/octo/web/branches"):
			reply(200, `[{"name":"main","commit":{"sha":"abc"}}]`)
		case strings.HasSuffix(r.URL.Path, "/repos/octo/web/hooks"):
			if r.Method == http.MethodGet {
				reply(200, `[]`)
				return
			}
			hookAuth = r.Header.Get("Authorization")
			reply(201, `{"id":1}`)
		case strings.HasSuffix(r.URL.Path, "/repos/octo/web"):
			reply(200, `{"name":"web","full_name":"octo/web","default_branch":"main"}`)
		default:
			reply(404, `{"message":"not found"}`)
		}
	}))
	t.Cleanup(srv.Close)

	secrets := newFakeGitConnSecrets()
	rt, db := newGitConnTestRouter(t, secrets, WithGitSourceSecrets(newFakeGitSourceSecrets()))
	rt.githubUser = &githubapp.Client{BaseURL: srv.URL, WebURL: srv.URL, HTTP: srv.Client()}
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")

	var status githubConnectStatusResource
	rec := gcRequest(t, rt, cookie, http.MethodGet, "/api/v1/github-connect", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil || status.Available {
		t.Fatalf("without a client id the option must be off: %d %s", rec.Code, rec.Body.String())
	}
	if rec = gcRequest(t, rt, cookie, http.MethodPost, "/api/v1/github-connect/start", ""); rec.Code != http.StatusConflict {
		t.Fatalf("start without client id: %d %s", rec.Code, rec.Body.String())
	}

	t.Setenv("APP_GITHUB_SHARED_CLIENT_ID", "Iv1.shared")
	rec = gcRequest(t, rt, cookie, http.MethodPost, "/api/v1/github-connect/start", "")
	var start githubConnectStartResource
	if err := json.Unmarshal(rec.Body.Bytes(), &start); err != nil || start.UserCode != "AAAA-BBBB" {
		t.Fatalf("start: %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "dev-secret") {
		t.Fatalf("device code leaked: %s", rec.Body.String())
	}

	time.Sleep(1100 * time.Millisecond) // GitHub's polling interval
	rec = gcRequest(t, rt, cookie, http.MethodPost, "/api/v1/github-connect/poll", `{"flow_id":"`+start.FlowID+`"}`)
	var polled githubConnectPollResource
	if err := json.Unmarshal(rec.Body.Bytes(), &polled); err != nil || polled.Status != githubConnectConnected || polled.Connection == nil {
		t.Fatalf("poll: %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "ghu_") || strings.Contains(rec.Body.String(), "ghr_") {
		t.Fatalf("token leaked: %s", rec.Body.String())
	}
	id := polled.Connection.ID

	rec = gcRequest(t, rt, cookie, http.MethodGet, "/api/v1/git/repos?provider=github", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "octo/web") || !strings.Contains(rec.Body.String(), id) {
		t.Fatalf("repo list: %d %s", rec.Code, rec.Body.String())
	}
	rec = gcRequest(t, rt, cookie, http.MethodGet, "/api/v1/git-connections/"+id+"/branches?repo=octo/web", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "abc") {
		t.Fatalf("branches: %d %s", rec.Code, rec.Body.String())
	}
	// An install GitHub cannot reach still connects; the git poller deploys it.
	rec = gcRequest(t, rt, cookie, http.MethodPost, "/api/v1/git-connections/"+id+"/use-as-source", `{"app_name":"web","repo":"octo/web"}`)
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"webhook_registered":false`) || hookAuth != "" {
		t.Fatalf("use as source without a public url: %d %s", rec.Code, rec.Body.String())
	}
	setPrimaryDomain(t, db)
	rec = gcRequest(t, rt, cookie, http.MethodPost, "/api/v1/git-connections/"+id+"/use-as-source", `{"app_name":"web","repo":"octo/web"}`)
	if rec.Code >= 300 {
		t.Fatalf("use as source: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(hookAuth, "ghu_access") {
		t.Fatalf("webhook was not registered with the user token: %q", hookAuth)
	}
	gs, err := db.GetGitSource(t.Context(), "web")
	if err != nil || gs.ConnectionID != id || gs.RepoURL != "https://github.com/octo/web.git" {
		t.Fatalf("git source = %+v, err %v", gs, err)
	}
	if got := rt.connectionCloneToken(t.Context(), "web", gs.RepoURL); got != "ghu_access" {
		t.Fatalf("clone token not served for the picked repo")
	}
}
