package store

import (
	"context"
	"testing"
	"time"
)

func TestLoginGateForDomain_PreviewInherits(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	for name, domain := range map[string]string{"web": "a.test", "web-pr-1": "pr.a.test", "free": "free.test"} {
		if err := db.SaveDesiredService(ctx, DesiredService{Name: name, Image: "i", Port: 80, Domains: []string{domain}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SavePreviewEnvironment(ctx, PreviewEnvironment{ID: "p1", AppName: "web", PRNumber: 1, PreviewAppID: "web-pr-1", CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAppLoginGate(ctx, AppLoginGate{App: "web", Enabled: true, Allow: LoginGateAllowAdmins}); err != nil {
		t.Fatal(err)
	}
	for domain, want := range map[string]bool{"a.test": true, "pr.a.test": true, "free.test": false, "unknown.test": false} {
		g, ok, err := db.LoginGateForDomain(ctx, domain)
		if err != nil || ok != want || (ok && g.Allow != LoginGateAllowAdmins) {
			t.Errorf("%s: ok=%v allow=%q err=%v", domain, ok, g.Allow, err)
		}
	}
	if err := db.SetAppLoginGate(ctx, AppLoginGate{App: "web", Allow: "anyone"}); err == nil {
		t.Error("unknown preset was stored")
	}
}

func TestLoginGateForDomain_StaticSiteOnTrial(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	c := DeployCandidate{
		ID: "cand_1", AppName: "site", ServiceName: "site--try-1", Status: DeployCandidateBuilding, Host: "try-1.test",
		CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour),
	}
	if err := db.CreateDeployCandidate(ctx, c); err != nil {
		t.Fatal(err)
	}
	c.Status, c.StaticDir, c.StaticDigest = DeployCandidateRunning, "/data/static/site--try-1/abc", "sha256:1"
	if err := db.UpdateDeployCandidate(ctx, c); err != nil {
		t.Fatal(err)
	}
	if got, err := db.GetDeployCandidate(ctx, "site"); err != nil || got.StaticDir != c.StaticDir || got.StaticDigest != c.StaticDigest {
		t.Fatalf("stored = %+v, %v", got, err)
	}
	// No service owns the host, so only the row can say who may open it.
	if g, ok, err := db.LoginGateForDomain(ctx, "try-1.test"); err != nil || !ok || !g.Enabled || g.App != "site" {
		t.Fatalf("gate = %+v %v %v", g, ok, err)
	}
}
