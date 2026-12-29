package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/store"
)

type hookEnsuringFake struct {
	*hookListingFake
	found  bool
	err    error
	ensure int
	secret string
}

func (f *hookEnsuringFake) EnsureRepoWebhookEvents(_ context.Context, _, _, _, _, _, secret string) (bool, error) {
	f.ensure++
	f.secret = secret
	return f.found, f.err
}

func TestWebhookRepairEnsuresEvents(t *testing.T) {
	tests := []struct {
		name        string
		found       bool
		err         error
		wantCreates int
		wantState   string
	}{
		{"existing hook is patched, not duplicated", true, nil, 0, store.GitWebhookRegistered},
		{"no hook is created", false, nil, 1, store.GitWebhookRegistered},
		{"403 keeps the manual fallback", true, githubapp.ErrPermissionDenied, 0, store.GitWebhookFailed},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			base := &hookListingFake{fakeGitHubAppClient: &fakeGitHubAppClient{
				mintToken: githubapp.InstallationToken{Token: "ghs"},
				repo:      githubapp.Repo{FullName: "acme/web", Name: "web", OwnerLogin: "acme", DefaultBranch: "main"},
			}}
			fake := &hookEnsuringFake{hookListingFake: base, found: tc.found, err: tc.err}
			rt, cookie := repairSetup(t, base)
			rt.githubAppClient = fake
			res := registerHook(t, rt, cookie)
			if fake.ensure != 1 || fake.secret != "whsecret" || base.createHookCount != tc.wantCreates {
				t.Fatalf("ensure = %d creates = %d", fake.ensure, base.createHookCount)
			}
			if res.WebhookRegistration == nil || res.WebhookRegistration.State != tc.wantState {
				t.Fatalf("registration = %+v, want %s", res.WebhookRegistration, tc.wantState)
			}
		})
	}
}

type userHookFake struct {
	*githubapp.Client
	secrets []string
}

func (f *userHookFake) EnsureRepoWebhookEvents(_ context.Context, _, _, _, _, _, secret string) (bool, error) {
	f.secrets = append(f.secrets, secret)
	return true, nil
}

func TestAdoptedConnectionHookGetsOurSecret(t *testing.T) {
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		hook := "https://" + testPrimaryDomain + gitSourceWebhookPath("web")
		_, _ = w.Write([]byte(`[{"id":1,"config":{"url":"` + hook + `"}}]`))
	}))
	t.Cleanup(srv.Close)
	conns, secrets := newFakeGitConnSecrets(), newFakeGitSourceSecrets()
	rt, db := newTestRouterWithGiteaAndGitSource(t, conns, &fakeGiteaAppClient{}, secrets)
	fake := &userHookFake{Client: &githubapp.Client{BaseURL: srv.URL, WebURL: srv.URL, HTTP: srv.Client()}}
	rt.githubUser = fake
	conn := seedGitConn(t, db, conns, gitProviderGitHub, githubDeviceHost, "acme", true)
	seedApp(t, db, "web")
	setPrimaryDomain(t, db)
	if err := secrets.SetValue(ctx, store.GitSourceSecretsKey("web"), gitSourceSecretKey, "whsecret"); err != nil {
		t.Fatal(err)
	}
	gs := store.GitSource{ServiceName: "web", RepoURL: "https://github.com/acme/web.git", Branch: "main", BuildType: "dockerfile", AppAuth: true, ConnectionID: conn.ID}
	if err := db.SaveGitSource(ctx, gs); err != nil {
		t.Fatal(err)
	}

	rt.registerWebhookNow(ctx, "web", gs)

	if !slices.Equal(fake.secrets, []string{"whsecret"}) {
		t.Fatalf("ensured secrets = %v", fake.secrets)
	}
}
