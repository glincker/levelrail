package ingress_test

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/store/storetest"
)

func TestLoadAppFallbackResolverMatchesTheFullResolver(t *testing.T) {
	ctx := context.Background()
	db := storetest.Open(t)
	if err := db.SetAppDNSProvider(ctx, "own", store.DNSProviderChoice{Provider: ingress.ProviderCustom, CustomBaseDomain: "apps.example.com"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAppAutoHostOptOut(ctx, "off", true); err != nil {
		t.Fatal(err)
	}
	full := ingress.LoadFallbackResolver(ctx, db, "203.0.113.5")
	for _, app := range []string{"plain", "own", "off"} {
		want, wantOK := full.Domain(app)
		got, ok := ingress.LoadAppFallbackResolver(ctx, db, "203.0.113.5", app).Domain(app)
		if got != want || ok != wantOK {
			t.Errorf("%s: Domain() = %q, %v, want %q, %v", app, got, ok, want, wantOK)
		}
	}
}
