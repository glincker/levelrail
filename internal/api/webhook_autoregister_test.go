package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/gitlabapp"
	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/store"
)

func TestWebhookAutoRegisterRetriesOnlyNoPublicURL(t *testing.T) {
	fake := &hookListingFake{fakeGitHubAppClient: &fakeGitHubAppClient{
		mintToken: githubapp.InstallationToken{Token: "ghs"},
	}}
	rt, cookie := repairSetup(t, fake)
	ctx := context.Background()

	rt.recordWebhookRegistration(ctx, "web", errWebhookNoProvider)
	<-rt.autoRegisterWebhooks(ctx)
	if fake.createHookCount != 0 {
		t.Fatalf("creates = %d after another failure, want 0", fake.createHookCount)
	}

	rt.recordWebhookRegistration(ctx, "web", errWebhookNoPublicURL)
	<-rt.autoRegisterWebhooks(ctx)
	<-rt.autoRegisterWebhooks(ctx)
	if fake.createHookCount != 1 {
		t.Fatalf("creates = %d, want 1", fake.createHookCount)
	}
	got := getGitSourceResource(t, rt, cookie, "web").WebhookRegistration
	if got == nil || got.State != store.GitWebhookRegistered {
		t.Fatalf("registration = %+v, want registered", got)
	}
}

// movingHookFake can remove hooks and runs onCreate once, in the middle of a registration.
type movingHookFake struct {
	*hookListingFake
	onCreate func()
}

func (f *movingHookFake) CreateRepoWebhook(ctx context.Context, i, t, o, r, hookURL, secret string) error {
	if fn := f.onCreate; fn != nil {
		f.onCreate = nil
		fn()
	}
	if err := f.hookListingFake.CreateRepoWebhook(ctx, i, t, o, r, hookURL, secret); err != nil {
		return err
	}
	f.hooks[len(f.hooks)-1].ID = int64(f.createHookCount)
	return nil
}

func (f *movingHookFake) DeleteRepoWebhook(_ context.Context, _, _, _, _ string, id int64) error {
	f.hooks = slices.DeleteFunc(f.hooks, func(h githubapp.RepoWebhook) bool { return h.ID == id })
	return nil
}

func movingSetup(t *testing.T) (rt *Router, fake *movingHookFake, setPrimary func(string)) {
	t.Helper()
	fake = &movingHookFake{hookListingFake: &hookListingFake{fakeGitHubAppClient: &fakeGitHubAppClient{
		mintToken: githubapp.InstallationToken{Token: "ghs"},
	}}}
	rt, _ = repairSetup(t, fake.hookListingFake)
	rt.githubAppClient = fake
	db := rt.gitRel.(*store.DB)
	return rt, fake, func(domain string) {
		t.Helper()
		s, err := db.GetIngressSettings(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		s.PrimaryDomain = domain
		if err := db.UpdateIngressSettings(t.Context(), s); err != nil {
			t.Fatal(err)
		}
	}
}

func wantOneHookAt(t *testing.T, fake *movingHookFake, base string) {
	t.Helper()
	if len(fake.hooks) != 1 || fake.hooks[0].Config.URL != base+gitSourceWebhookPath("web") {
		t.Fatalf("hooks = %+v, want one under %s", fake.hooks, base)
	}
}

func TestWebhookFollowsPublicURL(t *testing.T) {
	rt, fake, setPrimary := movingSetup(t)
	ctx := t.Context()
	rt.recordWebhookRegistration(ctx, "web", errWebhookNoPublicURL)
	<-rt.autoRegisterWebhooks(ctx)
	wantOneHookAt(t, fake, "https://deploy.example.com")

	setPrimary("new.example.com")
	<-rt.autoRegisterWebhooks(ctx)
	wantOneHookAt(t, fake, "https://new.example.com")

	// The URL changes again while the job for the previous change is creating its hook.
	setPrimary("third.example.com")
	fake.onCreate = func() {
		setPrimary("fourth.example.com")
		<-rt.autoRegisterWebhooks(ctx)
	}
	<-rt.autoRegisterWebhooks(ctx)
	wantOneHookAt(t, fake, "https://fourth.example.com")
	if rt.webhookRegistrationRunning("web") {
		t.Fatal("the source is still claimed")
	}
}

func TestWebhookAutoRegisterNeedsPublicHTTPS(t *testing.T) {
	rt, fake, setPrimary := movingSetup(t)
	ctx := t.Context()
	setPrimary("")
	if err := rt.gitRel.(*store.DB).SetDashboardURL(ctx, "http://203.0.113.7:8080"); err != nil {
		t.Fatal(err)
	}
	rt.recordWebhookRegistration(ctx, "web", errWebhookNoPublicURL)
	<-rt.autoRegisterWebhooks(ctx)
	if fake.createHookCount != 0 {
		t.Fatalf("creates = %d on a plain http url, want 0", fake.createHookCount)
	}
	t.Setenv(envGitWebhookAllowPrivate, "true")
	<-rt.autoRegisterWebhooks(ctx)
	wantOneHookAt(t, fake, "http://203.0.113.7:8080")
}

func TestWebhookAutoRegisterSurvivesPanic(t *testing.T) {
	rt, fake, _ := movingSetup(t)
	ctx := t.Context()
	rt.recordWebhookRegistration(ctx, "web", errWebhookNoPublicURL)
	fake.onCreate = func() { panic("boom") }
	<-rt.autoRegisterWebhooks(ctx)
	if rt.webhookRegistrationRunning("web") {
		t.Fatal("a panic left the source claimed")
	}
	<-rt.autoRegisterWebhooks(ctx)
	wantOneHookAt(t, fake, "https://deploy.example.com")
}

// gitlabHookFake stacks a hook on every create, the way GitLab does.
type gitlabHookFake struct {
	*fakeGitLabAppClient
	hooks  []string
	refuse error
}

func (f *gitlabHookFake) CreateProjectWebhook(_ context.Context, _, _ string, _ int64, hookURL, _ string) error {
	f.hooks = append(f.hooks, hookURL)
	return nil
}

func (f *gitlabHookFake) HasProjectWebhook(_ context.Context, _, _ string, _ int64, hookURL string) (bool, error) {
	return slices.Contains(f.hooks, hookURL), f.refuse
}

func (f *gitlabHookFake) DeleteProjectWebhook(_ context.Context, _, _ string, _ int64, hookURL string) error {
	f.hooks = slices.DeleteFunc(f.hooks, func(h string) bool { return h == hookURL })
	return nil
}

func TestWebhookAutoRegisterGitLab(t *testing.T) {
	hookAt := func(base string) string { return base + gitSourceWebhookPath("web") }
	const first, second = "https://one.example.com", "https://two.example.com"
	tests := []struct {
		name      string
		existing  []string
		refuse    error
		wantHooks []string
		wantMoved []string
		wantError string
		movedErr  string
	}{
		{name: "creates and follows the url", wantHooks: []string{hookAt(first)}, wantMoved: []string{hookAt(second)}},
		{name: "leaves a hook added by hand alone", existing: []string{hookAt(first)}, wantHooks: []string{hookAt(first)},
			wantMoved: []string{hookAt(first)}, movedErr: errWebhookBaseChanged.Error()},
		{name: "names the missing permission", refuse: &gitprovider.APIError{StatusCode: http.StatusForbidden, Body: "raw provider body"},
			wantError: "by hand"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fake := &gitlabHookFake{hooks: tc.existing, refuse: tc.refuse, fakeGitLabAppClient: &fakeGitLabAppClient{
				projects: []gitlabapp.Project{{ID: 42, PathWithNamespace: "acme/web", HTTPURLToRepo: "https://gitlab.example.com/acme/web.git"}},
			}}
			secrets := newFakeGitSourceSecrets()
			rt, db := newTestRouterWithGitLabAndGitSource(t, authorizedGitLabSecrets(t), fake, secrets)
			seedGitLabAppConnection(t, db)
			seedWebApp(t, db)
			ctx := t.Context()
			if err := secrets.SetValue(ctx, store.GitSourceSecretsKey("web"), gitSourceSecretKey, "whsecret"); err != nil {
				t.Fatal(err)
			}
			if err := db.SaveGitSource(ctx, store.GitSource{ServiceName: "web", RepoURL: "https://gitlab.example.com/acme/web.git", Branch: "main", BuildType: "dockerfile"}); err != nil {
				t.Fatal(err)
			}
			check := func(base string, want []string, wantErr string) {
				t.Helper()
				s, err := db.GetIngressSettings(ctx)
				if err != nil {
					t.Fatal(err)
				}
				s.PrimaryDomain = strings.TrimPrefix(base, "https://")
				if err := db.UpdateIngressSettings(ctx, s); err != nil {
					t.Fatal(err)
				}
				<-rt.autoRegisterWebhooks(ctx)
				<-rt.autoRegisterWebhooks(ctx)
				if !slices.Equal(fake.hooks, want) {
					t.Fatalf("hooks = %v, want %v", fake.hooks, want)
				}
				rel, err := db.GetGitSourceReliability(ctx, "web")
				if err != nil {
					t.Fatal(err)
				}
				if (rel.WebhookError == "") != (wantErr == "") || !strings.Contains(rel.WebhookError, wantErr) || strings.Contains(rel.WebhookError, "raw provider body") {
					t.Fatalf("error = %q, want %q", rel.WebhookError, wantErr)
				}
				if tc.refuse != nil && missingHookPermission(rel.WebhookError) != webhookPermissions[gitProviderGitLab] {
					t.Fatalf("missing permission not named in %q", rel.WebhookError)
				}
			}
			rt.recordWebhookRegistration(ctx, "web", errWebhookNoPublicURL)
			check(first, tc.wantHooks, tc.wantError)
			if tc.existing != nil {
				state := func() string {
					rel, err := db.GetGitSourceReliability(ctx, "web")
					if err != nil {
						t.Fatal(err)
					}
					return provenWebhookState(rel)
				}
				if got := state(); got != store.GitWebhookFound {
					t.Fatalf("a hook added by hand is %q before any delivery", got)
				}
				if err := db.NoteGitSourceHead(ctx, "web", "sha1", time.Now().Add(time.Minute), true); err != nil {
					t.Fatal(err)
				}
				if got := state(); got != store.GitWebhookRegistered {
					t.Fatalf("a hook that delivered is %q", got)
				}
			}
			if tc.wantMoved != nil {
				check(second, tc.wantMoved, tc.movedErr)
			}
		})
	}
}

func TestProviderRepoPath(t *testing.T) {
	for _, tc := range []struct{ provider, url, want string }{
		{gitProviderBitbucketServer, "https://bitbucket.corp/scm/PROJ/app.git", "PROJ/app"},
		{gitProviderBitbucketServer, "https://corp.example/bitbucket/scm/PROJ/app.git", "PROJ/app"},
		{gitProviderBitbucketServer, "ssh://git@bitbucket.corp:7999/PROJ/app.git", "PROJ/app"},
		{gitProviderAzureDevOps, "https://dev.azure.com/acme/Shop/_git/app", "Shop/app"},
		{gitProviderAzureDevOps, "https://dev.azure.com/acme/My%20Shop/_git/app", "My Shop/app"},
		{gitProviderAzureDevOps, "https://dev.azure.com/acme/_git/app", "app/app"},
		{gitProviderAzureDevOps, "https://acme.visualstudio.com/Shop/_git/app", "Shop/app"},
		{gitProviderAzureDevOps, "https://acme.visualstudio.com/DefaultCollection/_git/app", "app/app"},
		{gitProviderAzureDevOps, "git@ssh.dev.azure.com:v3/acme/Shop/app", "Shop/app"},
		{gitProviderBitbucket, "https://bitbucket.org/acme/app.git", "acme/app"},
	} {
		host, path := repoHostAndPath(tc.url)
		if got := providerRepoPath(tc.provider, host, path); got != tc.want {
			t.Errorf("%s = %q, want %q", tc.url, got, tc.want)
		}
	}
}

func TestWebhookPermissionErrorKeepsOtherFailures(t *testing.T) {
	rt := &Router{}
	unauthorized := &gitprovider.APIError{StatusCode: http.StatusUnauthorized}
	if err := webhookPermissionError(rt.gitlabAdapter(), unauthorized); !errors.Is(err, unauthorized) {
		t.Errorf("an expired sign in was reported as a missing permission: %v", err)
	}
	if err := webhookPermissionError(rt.azureDevOpsAdapter(), unauthorized); missingHookPermission(err.Error()) == "" {
		t.Errorf("a refused token does not name the permission: %v", err)
	}
}
