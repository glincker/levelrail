package api

import (
	"context"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/githubapp"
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
