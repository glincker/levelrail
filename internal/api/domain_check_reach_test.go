package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDomainCheckExpectsTheTailnetAddressWhenPrivate(t *testing.T) {
	rt, _, db := privateAccessFixture(t, false, tailnetIface)
	rt.domainReach = db
	rt.lookupHost = func(context.Context, string) ([]string, error) {
		return []string{"100.101.2.3"}, nil
	}
	ctx := context.Background()
	if err := db.SetDomainReachOverride(ctx, "p.example.com", "tailnet"); err != nil {
		t.Fatal(err)
	}
	res := rt.runDomainCheck(ctx, "p.example.com", "203.0.113.5")
	if res.Status != domainCheckStatusConnected || res.ExpectedHost != "100.101.2.3" {
		t.Fatalf("status %q expected host %q", res.Status, res.ExpectedHost)
	}
}

func TestDomainCheckHidesTheTailnetAddressOfForeignDomains(t *testing.T) {
	rt, cookie, db := privateAccessFixture(t, false, tailnetIface)
	rt.domainReach = db
	rt.detectPublicIPs = func(context.Context) []string { return []string{"203.0.113.5"} }
	rt.lookupHost = func(context.Context, string) ([]string, error) { return []string{"198.51.100.9"}, nil }
	rt.publicLookup = func(context.Context, string) []resolverResult { return nil }
	if err := db.SetDomainReachOverride(t.Context(), "p.example.com", "tailnet"); err != nil {
		t.Fatal(err)
	}
	// proxied owns p.example.com; a .ts.net name is tailnet mode for anyone who asks.
	for path, want := range map[string]bool{
		"proxied/domains/p.example.com": true,
		"direct/domains/p.example.com":  false,
		"direct/domains/x.t.ts.net":     false,
	} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/"+path+"/check", ""))
		if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "100.101.2.3") != want {
			t.Errorf("%s: status %d, tailnet address shown should be %v: %s", path, rec.Code, want, rec.Body.String())
		}
	}
}
