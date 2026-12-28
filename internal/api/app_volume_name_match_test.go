package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestPrefixMatches(t *testing.T) {
	t.Parallel()
	services := []store.DesiredService{{Name: "web"}, {Name: "web-api"}, {Name: "shop-db", AppID: "s"}, {Name: "shop", AppID: "s"}}
	for _, tc := range []struct {
		name, owner string
		want        int
	}{
		{"app-web-data", "web", 0},
		{"app-web-api-x", "web", 1},
		{"app-web-api-x", "web-api", 1},
		{"app-shop-db-x", "shop", 0},
	} {
		if got := prefixMatches(tc.name, tc.owner, services); len(got) != tc.want {
			t.Errorf("prefixMatches(%q, %q) = %d, want %d", tc.name, tc.owner, len(got), tc.want)
		}
	}
}

func TestRefuseSharedVolumeRestore(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	save := func(name string) {
		t.Helper()
		if err := db.SaveDesiredService(context.Background(), store.DesiredService{
			Name: name, Image: "levelrail/thesvg:abc1234",
			Volumes: []store.ServiceVolume{{Name: "app-web-api-x", ContainerPath: "/data"}},
		}); err != nil {
			t.Fatalf("seed %q: %v", name, err)
		}
	}
	refused := func() bool {
		rec := httptest.NewRecorder()
		return rt.refuseSharedVolumeRestore(rec, httptest.NewRequest(http.MethodPost, "/", nil), "web-api", "app-web-api-x")
	}
	save("web-api")
	if refused() {
		t.Fatal("an app's own volume restores in place")
	}
	save("web")
	if !refused() {
		t.Fatal("want a refusal when another matching app mounts the volume")
	}
}

func TestOtherVolumeMounter(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	save := func(name, appID string) {
		t.Helper()
		if err := db.SaveDesiredService(context.Background(), store.DesiredService{
			Name: name, AppID: appID, Image: "levelrail/thesvg:abc1234",
			Volumes: []store.ServiceVolume{{Name: "shared-data", ContainerPath: "/data"}},
		}); err != nil {
			t.Fatalf("seed %q: %v", name, err)
		}
	}
	check := func(want string) {
		t.Helper()
		got, err := rt.otherVolumeMounter(context.Background(), "shop-web", "shared-data")
		if err != nil || got != want {
			t.Fatalf("otherVolumeMounter = %q, %v, want %q", got, err, want)
		}
	}
	if err := db.SaveApp(context.Background(), store.App{ID: "shop", Name: "shop", CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	save("shop-web", "shop")
	save("shop-worker", "shop")
	check("")
	save("reports", "")
	check("reports")
}
