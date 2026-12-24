package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/store"
)

// Recorded payload shapes of the GitHub releases, commits and compare endpoints.
func TestDraftGitHubRelease(t *testing.T) {
	sha, other := strings.Repeat("a", 40), strings.Repeat("b", 40)
	for name, tc := range map[string]struct {
		tagAt, released string
		created         bool
		wantErr         string
	}{
		"new tag":           {created: true},
		"tag of the run":    {tagAt: sha, created: true},
		"already released":  {tagAt: sha, released: "https://github.example/r/v2"},
		"tag of other code": {tagAt: other, wantErr: "another commit"},
	} {
		t.Run(name, func(t *testing.T) {
			var body struct {
				githubapp.DraftReleaseRequest
				Draft bool `json:"draft"`
			}
			posts, otherWrites := 0, 0
			reply := func(w http.ResponseWriter, v string) {
				if v == "" {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				_, _ = w.Write([]byte(v))
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, path, _ := strings.Cut(r.URL.Path, "/repos/acme/web/")
				switch {
				case r.Method != http.MethodGet && (r.Method != http.MethodPost || path != "releases"):
					otherWrites++
					reply(w, "")
				case r.Method == http.MethodPost:
					posts++
					_ = json.NewDecoder(r.Body).Decode(&body)
					w.WriteHeader(http.StatusCreated)
					_, _ = w.Write([]byte(`{"tag_name":"v2","html_url":"https://github.example/r/v2"}`))
				case path == "commits/tags/v2" && tc.tagAt != "":
					reply(w, `{"sha":"`+tc.tagAt+`"}`)
				case path == "releases/tags/v2" && tc.released != "":
					reply(w, `{"tag_name":"v2","html_url":"`+tc.released+`"}`)
				case path == "releases/latest":
					reply(w, `{"tag_name":"v1","html_url":"x"}`)
				case path == "compare/v1..."+sha:
					reply(w, `{"total_commits":4,"commits":[
						{"sha":"1111111aaaa","commit":{"message":"feat(cart): thank @alice\n\nbody"},"parents":[{}]},
						{"sha":"2222222aaaa","commit":{"message":"fix: rounding"},"parents":[{}]},
						{"sha":"3333333aaaa","commit":{"message":"Merge branch x"},"parents":[{},{}]}]}`)
				default:
					reply(w, "")
				}
			}))
			defer srv.Close()
			c := githubapp.NewClient()
			c.HTTP = srv.Client()
			rel, created, err := draftGitHubRelease(context.Background(), c, releaseTarget{srv.URL, "tok", "acme", "web"},
				pipeline.ReleaseRequest{App: "web", Tag: "v2", SHA: sha}, func(string) {})
			if otherWrites != 0 {
				t.Fatalf("%d writes besides creating the draft", otherWrites)
			}
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) || posts != 0 {
					t.Fatalf("err = %v, posts = %d", err, posts)
				}
				return
			}
			if err != nil || created != tc.created || (posts == 1) != tc.created || rel.HTMLURL != "https://github.example/r/v2" {
				t.Fatalf("rel = %+v created = %v posts = %d err = %v", rel, created, posts, err)
			}
			if !created {
				return
			}
			want := "## Features\n\n- thank @\u200balice (1111111)\n\n## Fixes\n\n- rounding (2222222)\n\n1 more commits are not listed.\n\nChanges since v1."
			if !body.Draft || body.TagName != "v2" || body.TargetCommitish != sha || body.Name != "v2" || body.Body != want {
				t.Fatalf("request = %+v", body)
			}
		})
	}
}

const releasePipelineYAML = "version: 1\nname: rel\non: { manual: {} }\njobs:\n  t:\n    steps:\n      - uses: release\n        with: { tag: v1 }\n"

func TestDraftReleaseRefusesTeamConnectedSource(t *testing.T) {
	secrets, client := newFakeGitHubAppSecrets(), &fakeGitHubAppClient{mintToken: githubapp.InstallationToken{Token: "ghs_release"}}
	rt, db := newTestRouterWithGitHubApp(t, secrets, client)
	ctx := context.Background()
	seedInstalledGitHubApp(t, db, secrets)
	seedScheduledTaskApp(t, db, "web")
	gs := store.GitSource{ServiceName: "web", RepoURL: "https://github.com/octocat/other-team", Branch: "main", CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	draft := func(appAuth bool) error {
		t.Helper()
		if err := db.SaveGitSourceWithAppAuth(ctx, gs, appAuth); err != nil {
			t.Fatal(err)
		}
		_, err := rt.DraftRelease(ctx, pipeline.ReleaseRequest{App: "web", Tag: "v1", SHA: strings.Repeat("a", 40)}, func(string) {})
		return err
	}
	if err := draft(false); !errors.Is(err, errReleaseNeedsAppSource) || client.gotInstallID != 0 {
		t.Fatalf("err = %v, minted for installation %d, want a refusal before minting", err, client.gotInstallID)
	}
	// The same source with the App allowed gets as far as minting, so the refusal above is the flag's.
	if err := draft(true); errors.Is(err, errReleaseNeedsAppSource) || client.gotInstallID != 7 {
		t.Fatalf("err = %v, installation %d, want the App token minted", err, client.gotInstallID)
	}
}

func TestReleaseStepsNeedInstanceAuthor(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	body := jsonBody(t, map[string]string{"name": "rel", "yaml": releasePipelineYAML})
	owner := f.members[store.TeamRoleOwner]
	if rec := apiDo(t, f.rt, f.cookies[store.TeamRoleOwner], http.MethodPost, "/api/v1/apps/"+appA+"/pipelines", body); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), msgReleaseTeamScoped) {
		t.Fatalf("team owner save = %d %s", rec.Code, rec.Body.String())
	}
	id, err := f.db.ServiceInstanceID(ctx, appA)
	if err != nil {
		t.Fatal(err)
	}
	saved := store.Pipeline{AppName: appA, GrantType: store.PrincipalTypeUser, GrantID: owner.ID, GrantPins: `{"app:` + appA + `":"` + id + `"}`}
	steps := pipeline.Privileged{ReleaseApps: []string{appA}}
	if err := f.rt.AuthorizeSaved(ctx, saved, steps); err == nil || err.Error() != msgReleaseTeamScoped {
		t.Fatalf("team owner as saved author = %v", err)
	}
	if err := f.db.AddTeamMember(ctx, store.DefaultTeamID, owner.ID, store.TeamRoleDeveloper); err != nil {
		t.Fatal(err)
	}
	if err := f.rt.AuthorizeSaved(ctx, saved, steps); err != nil {
		t.Fatalf("default team member as saved author = %v", err)
	}
}

func TestReleaseStepsRefuseAgents(t *testing.T) {
	rt, db, runner := newPipelineRouter(t)
	ctx := context.Background()
	seedScheduledTaskApp(t, db, "web")
	if err := db.UpdateAIControlSettings(ctx, "admin", []string{"dev", "production", "custom"}, "test"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceEnvironment(ctx, "web", "env_dev"); err != nil {
		t.Fatal(err)
	}
	admin := loginTestSession(t, rt, db)
	rec := apiDo(t, rt, admin, http.MethodPost, "/api/v1/agents", `{"name":"coder","client_kind":"claude-code","abilities":["read","write","deploy"]}`)
	var agent agentTokenResponse
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &agent) != nil {
		t.Fatalf("create agent = %d %s", rec.Code, rec.Body.String())
	}
	body := jsonBody(t, map[string]string{"name": "rel", "yaml": releasePipelineYAML})
	if rec := apiDo(t, rt, admin, http.MethodPost, "/api/v1/apps/web/pipelines", body); rec.Code != http.StatusCreated {
		t.Fatalf("admin save = %d %s", rec.Code, rec.Body.String())
	}
	p, err := db.GetPipelineByName(ctx, "web", "rel")
	if err != nil {
		t.Fatal(err)
	}
	steps := pipeline.Privileged{ReleaseApps: []string{"web"}}
	if err := rt.AuthorizeSaved(ctx, p, steps); err != nil {
		t.Fatalf("admin as saved author = %v", err)
	}
	now := time.Now().UTC()
	if _, err := db.CreatePipelineRun(ctx, store.PipelineRun{ID: "r1", PipelineID: p.ID, AppName: "web", TriggerKind: "manual", Definition: releasePipelineYAML, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	d, err := db.AddPipelineWebhookDelivery(ctx, store.PipelineWebhookDelivery{ID: "d1", PipelineID: p.ID, ReceivedAt: now, Outcome: store.WebhookOutcomeStarted})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, method, path, body string }{
		{"save", http.MethodPost, "pipelines", jsonBody(t, map[string]string{"name": "mine", "yaml": releasePipelineYAML})},
		{"update", http.MethodPut, "pipelines/rel", body},
		{"run", http.MethodPost, "pipelines/rel/runs", `{}`},
		{"rerun", http.MethodPost, "pipeline-runs/r1/rerun", ""},
		{"rerun failed", http.MethodPost, "pipeline-runs/r1/rerun?failed=true", ""},
		{"retry", http.MethodPost, "pipeline-runs/r1/jobs/t/retry", ""},
		{"replay", http.MethodPost, "pipelines/rel/webhook/deliveries/" + d.ID + "/replay", ""},
	} {
		if rec := gateDo(rt, c.method, "/api/v1/apps/web/"+c.path, agent.Token, c.body); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), msgReleaseAgent) {
			t.Errorf("%s = %d %s", c.name, rec.Code, rec.Body.String())
		}
	}
	if len(runner.started)+len(runner.jobCalls) != 0 {
		t.Fatalf("runner reached: %v %v", runner.started, runner.jobCalls)
	}
	tokens, err := db.ListAPITokens(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, tok := range tokens {
		if _, err := db.AgentForToken(ctx, tok.ID); err == nil {
			p.GrantType, p.GrantID = store.PrincipalTypeToken, tok.ID
		}
	}
	if err := rt.AuthorizeSaved(ctx, p, steps); err == nil || err.Error() != msgReleaseAgent {
		t.Fatalf("agent as saved author = %v", err)
	}
	// A token can carry only an agent label, with no registered agent behind it.
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "t-label", Name: "t-label", TokenHash: hashToken("secret-label"), AgentName: "coder",
		Abilities: []string{AbilityRead, AbilityWrite, AbilityWriteSensitive, AbilityDeploy}}); err != nil {
		t.Fatal(err)
	}
	if rec := gateDo(rt, http.MethodPost, "/api/v1/apps/web/pipelines/rel/runs", "secret-label", `{}`); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), msgReleaseAgent) {
		t.Errorf("labeled token run = %d %s", rec.Code, rec.Body.String())
	}
	p.GrantType, p.GrantID = store.PrincipalTypeToken, "t-label"
	if err := rt.AuthorizeSaved(ctx, p, steps); err == nil || err.Error() != msgReleaseAgent {
		t.Fatalf("labeled token as saved author = %v", err)
	}
}
