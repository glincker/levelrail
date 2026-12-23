package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const previewTestDomain = "preview.example.com"

func takeHostByApp(t *testing.T, f *lifecycleFixture, host string) {
	t.Helper()
	if _, _, err := f.db.EditServiceDomains(context.Background(), "web", func(cur []string) ([]string, error) { return append(cur, host), nil }); err != nil {
		t.Fatalf("give web the domain: %v", err)
	}
}

func takeHostByPreview(t *testing.T, f *lifecycleFixture, host string) {
	t.Helper()
	id, err := store.NewPreviewEnvironmentID()
	if err != nil {
		t.Fatal(err)
	}
	err = f.db.SavePreviewEnvironment(context.Background(), store.PreviewEnvironment{
		ID: id, AppName: "other", PRNumber: 3, PreviewAppID: "other-pr-3", Domain: host,
		Status: store.PreviewStatusActive, CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z",
	})
	if err != nil {
		t.Fatalf("save other preview: %v", err)
	}
}

// A base name owned by another app or another preview is never taken over: a numbered name is used.
func TestPreviewDomainNeverShadowsTakenName(t *testing.T) {
	for name, take := range map[string]func(*testing.T, *lifecycleFixture, string){"app domain": takeHostByApp, "other preview": takeHostByPreview} {
		t.Run(name, func(t *testing.T) {
			f := previewDomainFixture(t)
			setPreviewSetting(t, f, runtimesettings.KeyPreviewsDomain, `"`+previewTestDomain+`"`)
			take(t, f, "web-pr-9."+previewTestDomain)
			got, err := f.rt.previewHostFor(context.Background(), "web", 9, "")
			if err != nil || got != "web-pr-9-2."+previewTestDomain {
				t.Fatalf("host = %q err %v, want the numbered name", got, err)
			}
		})
	}
}

// With every candidate taken the preview fails with a reason instead of going Active on the old naming.
func TestPreviewDomainNoFreeNameFailsPreview(t *testing.T) {
	f := previewDomainFixture(t)
	ctx := context.Background()
	setPreviewSetting(t, f, runtimesettings.KeyPreviewsDomain, `"`+previewTestDomain+`"`)
	setPreviewSetting(t, f, runtimesettings.KeyPreviewsDomainCollisions, `1`)
	takeHostByApp(t, f, "web-pr-9."+previewTestDomain)
	takeHostByPreview(t, f, "web-pr-9-2."+previewTestDomain)

	if _, err := f.rt.previewHostFor(ctx, "web", 9, ""); err == nil || !strings.Contains(err.Error(), "no free preview name") {
		t.Fatalf("err = %v, want no free name", err)
	}
	if rec := f.send("opened", 9, "sha1"); rec.Code != http.StatusInternalServerError {
		t.Fatalf("open: %d %s", rec.Code, rec.Body.String())
	}
	p, err := f.db.GetPreviewEnvironmentByAppAndPR(ctx, "web", 9)
	if err != nil || p.Status != store.PreviewStatusFailed || !strings.Contains(p.StatusReason, "no free preview name") {
		t.Fatalf("preview = %+v err %v, want failed with the reason", p, err)
	}
}

type failingPreviewLister struct{ PreviewEnvironmentStore }

func (failingPreviewLister) ListPreviewEnvironments(context.Context) ([]store.PreviewEnvironment, error) {
	return nil, errors.New("db down")
}

// A store error is returned as an error, never read as "the name is taken".
func TestPreviewHostTakenReturnsStoreError(t *testing.T) {
	f := previewDomainFixture(t)
	setPreviewSetting(t, f, runtimesettings.KeyPreviewsDomain, `"`+previewTestDomain+`"`)
	f.rt.previewEnvironments = failingPreviewLister{f.rt.previewEnvironments}
	if _, err := f.rt.previewHostTaken(context.Background(), "web-pr-9."+previewTestDomain, "web-pr-9"); err == nil {
		t.Fatal("store error was swallowed")
	}
	_, err := f.rt.previewHostFor(context.Background(), "web", 9, "")
	if err == nil || strings.Contains(err.Error(), "no free preview name") {
		t.Fatalf("err = %v, want a store error rather than a full name space", err)
	}
}

// A saved host outside the current preview domain is replaced on the next deploy, and its records removed.
func TestPreviewDomainChangedDomainMovesSavedHost(t *testing.T) {
	f := previewDomainFixture(t)
	ctx := context.Background()
	if rec := f.send("opened", 42, "sha1"); rec.Code != http.StatusOK {
		t.Fatalf("open off: %d", rec.Code)
	}
	p, _ := f.db.GetPreviewEnvironmentByAppAndPR(ctx, "web", 42)
	if p.Domain != "web-pr-42.apps.example.com" {
		t.Fatalf("feature off: domain %q", p.Domain)
	}

	setPreviewSetting(t, f, runtimesettings.KeyPreviewsDomain, `"`+previewTestDomain+`"`)
	seedPreviewWildcard(f)
	if rec := f.send("synchronize", 42, "sha2"); rec.Code != http.StatusOK {
		t.Fatalf("push on: %d", rec.Code)
	}
	p, _ = f.db.GetPreviewEnvironmentByAppAndPR(ctx, "web", 42)
	if p.Domain != "web-pr-42."+previewTestDomain {
		t.Fatalf("feature on: domain %q, want one under %s", p.Domain, previewTestDomain)
	}
	if hasRecord(f.dns.recs, "web-pr-42.apps") {
		t.Errorf("old host record left behind: %v", f.dns.recs)
	}

	setPreviewSetting(t, f, runtimesettings.KeyPreviewsDomain, `"other.example.com"`)
	if got, err := f.rt.previewHostFor(ctx, "web", 42, ""); err != nil || got != "web-pr-42.other.example.com" {
		t.Fatalf("after domain change host = %q err %v", got, err)
	}
}

// A branch deploy keeps its -br- name, never takes a pull request label and stores its host.
func TestBranchDeployPreviewDomainHost(t *testing.T) {
	rt, db, secret, _ := setUpPreviewApp(t)
	ctx := context.Background()
	rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "", false })
	setBranchDeployPolicy(t, rt, db, `{"mode":"all"}`)
	// This test is about hosts; the default gate needs a master key this fixture does not have.
	if err := db.SavePreviewAppSettings(ctx, store.PreviewAppSettings{AppName: "web", GateBasicAuth: false}); err != nil {
		t.Fatal(err)
	}

	if rec := sendBranchPush(rt, secret, "refs/heads/pr-12", "sha1"); rec.Code != http.StatusOK {
		t.Fatalf("off: %d", rec.Code)
	}
	if _, err := rt.runtimeSettings.Set(ctx, runtimesettings.KeyPreviewsDomain, []byte(`"`+previewTestDomain+`"`), "test"); err != nil {
		t.Fatal(err)
	}
	if rec := sendBranchPush(rt, secret, "refs/heads/pr-12", "sha2"); rec.Code != http.StatusOK {
		t.Fatalf("on: %d", rec.Code)
	}
	row, err := db.GetBranchDeployBySlug(ctx, "web", "pr-12")
	if err != nil || row.Domain != "web-br-pr-12."+previewTestDomain {
		t.Fatalf("row = %+v err %v, want the -br- host stored", row, err)
	}
	if got, ok, herr := rt.branchDomainHost(ctx, "web", "pr-12", row.DeployAppID); herr != nil || !ok || got != row.Domain {
		t.Fatalf("host = %q err %v, want the stored %q", got, herr, row.Domain)
	}
}
