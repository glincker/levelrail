package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/gitlabapp"
	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/store"
)

func TestRegisterWebhookNowNeverStacksAHook(t *testing.T) {
	const base = "https://one.example.com"
	hook := base + gitSourceWebhookPath("web")
	tests := []struct {
		name      string
		existing  []string
		refuse    error
		wantHooks []string
		wantState string
		again     bool
		noLookup  bool
	}{
		{name: "creates a missing hook", wantHooks: []string{hook}, wantState: store.GitWebhookRegistered},
		{name: "records an existing hook", existing: []string{hook}, wantHooks: []string{hook}, wantState: store.GitWebhookFound},
		{name: "a hook we registered before is found, not proven", again: true, wantHooks: []string{hook}, wantState: store.GitWebhookFound},
		{name: "does not create without a way to look", noLookup: true, wantState: store.GitWebhookFailed},
		{name: "does not create when looking fails", refuse: &gitprovider.APIError{StatusCode: http.StatusForbidden}, wantState: store.GitWebhookFailed},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fake := &gitlabHookFake{hooks: tc.existing, refuse: tc.refuse, fakeGitLabAppClient: &fakeGitLabAppClient{
				projects: []gitlabapp.Project{{ID: 42, PathWithNamespace: "acme/web", HTTPURLToRepo: "https://gitlab.example.com/acme/web.git"}},
			}}
			var client GitLabAppClient = fake
			if tc.noLookup {
				client = struct{ GitLabAppClient }{fake}
			}
			secrets := newFakeGitSourceSecrets()
			rt, db := newTestRouterWithGitLabAndGitSource(t, authorizedGitLabSecrets(t), client, secrets)
			seedGitLabAppConnection(t, db)
			seedWebApp(t, db)
			ctx := t.Context()
			if err := secrets.SetValue(ctx, store.GitSourceSecretsKey("web"), gitSourceSecretKey, "whsecret"); err != nil {
				t.Fatal(err)
			}
			gs := store.GitSource{ServiceName: "web", RepoURL: "https://gitlab.example.com/acme/web.git", Branch: "main", BuildType: "dockerfile", AppAuth: true}
			if err := db.SaveGitSource(ctx, gs); err != nil {
				t.Fatal(err)
			}
			s, err := db.GetIngressSettings(ctx)
			if err != nil {
				t.Fatal(err)
			}
			s.PrimaryDomain = "one.example.com"
			if err := db.UpdateIngressSettings(ctx, s); err != nil {
				t.Fatal(err)
			}

			rt.registerWebhookNow(ctx, "web", gs)
			if tc.again {
				rt.registerWebhookNow(ctx, "web", gs)
			}

			if !slices.Equal(fake.hooks, tc.wantHooks) {
				t.Fatalf("hooks = %v, want %v", fake.hooks, tc.wantHooks)
			}
			rel, err := db.GetGitSourceReliability(ctx, "web")
			if err != nil {
				t.Fatal(err)
			}
			if rel.WebhookState != tc.wantState {
				t.Fatalf("state = %q (%s), want %q", rel.WebhookState, rel.WebhookError, tc.wantState)
			}
		})
	}
}

func TestQuotaLimitsRoundCPU(t *testing.T) {
	got, err := quotaLimitsResource{MaxCPU: 4.1}.amounts()
	if err != nil || got.NanoCPUs != 4_100_000_000 {
		t.Fatalf("nano cpus = %d, %v; want 4100000000", got.NanoCPUs, err)
	}
}

// Gitea updates a hook of its own URL while creating, so no lookup may run ahead of it.
func TestRegisterWebhookNowLeavesGiteaToItsCreatePath(t *testing.T) {
	fake := &fakeGiteaAppClient{}
	conns, secrets := newFakeGitConnSecrets(), newFakeGitSourceSecrets()
	rt, db := newTestRouterWithGiteaAndGitSource(t, conns, fake, secrets)
	seedGitConn(t, db, conns, gitProviderGitea, "gitea.example.com", "acme", true)
	seedApp(t, db, "web")
	setPrimaryDomain(t, db)
	ctx := t.Context()
	if err := secrets.SetValue(ctx, store.GitSourceSecretsKey("web"), gitSourceSecretKey, "whsecret"); err != nil {
		t.Fatal(err)
	}
	gs := store.GitSource{ServiceName: "web", RepoURL: "https://gitea.example.com/acme/web.git", Branch: "main", BuildType: "dockerfile", AppAuth: true}
	if err := db.SaveGitSource(ctx, gs); err != nil {
		t.Fatal(err)
	}

	rt.registerWebhookNow(ctx, "web", gs)

	rel, err := db.GetGitSourceReliability(ctx, "web")
	if err != nil || rel.WebhookState != store.GitWebhookRegistered {
		t.Fatalf("state = %q (%s), %v; want registered", rel.WebhookState, rel.WebhookError, err)
	}
}

func TestGitHubQuickConnectLooksForTheHook(t *testing.T) {
	const hook = "https://one.example.com/hook"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"id":1,"config":{"url":"` + hook + `"}}]`))
	}))
	t.Cleanup(srv.Close)
	rt, _ := newGitConnTestRouter(t, newFakeGitConnSecrets())
	client := &githubapp.Client{BaseURL: srv.URL, WebURL: srv.URL, HTTP: srv.Client()}
	conn := store.GitConnection{Provider: gitProviderGitHub, InstanceURL: githubDeviceURL}
	look := func(c GitHubUserClient) (bool, error) {
		rt.githubUser = c
		adapter, ok := rt.gitAdapter(gitProviderGitHub)
		if !ok || adapter.hookExists == nil {
			t.Fatal("quick connect has no hook lookup")
		}
		return adapter.hookExists(t.Context(), conn, "at", "octo/web", hook)
	}

	if found, err := look(client); err != nil || !found {
		t.Fatalf("found = %v, %v; want the listed hook", found, err)
	}
	if _, err := look(struct{ GitHubUserClient }{client}); !errors.Is(err, errWebhookLookupUnsupported) {
		t.Fatalf("err = %v, want lookup unsupported", err)
	}
}
