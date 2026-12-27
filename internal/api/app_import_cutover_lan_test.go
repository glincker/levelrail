package api

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestAppImportRoutingKeepsAccessRules(t *testing.T) {
	const public = "app.example.com"
	stubLANNetwork(t)
	f := previewDomainSetupFixture(t)
	seedAppWithDomains(t, f.db)
	if err := f.db.CreateStandaloneDomain(t.Context(), store.StandaloneDomain{Domain: public, Target: "127.0.0.1:3000", TargetKind: "port"}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.SetDomainBasicAuth(t.Context(), public, "ops"); err != nil {
		t.Fatal(err)
	}
	editor, ok := f.rt.apps.(serviceDomainsEditor)
	if !ok {
		t.Fatal("no domain editor")
	}
	it := store.AppImportItem{TargetName: "web", State: store.AppImportVerified, Domains: []string{public, "web.local"}}
	err := f.rt.enableAppImportRouting(t.Context(), editor, &it, routeAppImportRequest{Enable: true})
	if err == nil || !strings.Contains(err.Error(), "web.local would open it without them") {
		t.Fatalf("err: %v", err)
	}
	svc, err := f.db.GetDesiredService(t.Context(), "web")
	if err != nil {
		t.Fatal(err)
	}
	if len(svc.Domains) != 0 || it.State != store.AppImportVerified {
		t.Errorf("half applied: %v %s", svc.Domains, it.State)
	}
}
