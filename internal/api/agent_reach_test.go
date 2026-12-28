package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestAgentLimitsOnBodyNamedTargets(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.UpdateAIControlSettings(ctx, "operate", []string{"dev", "production", "custom"}, "test"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"devdb", "proddb"} {
		if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: name, Engine: "postgres", Version: "16"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SetDatabaseEnvironment(ctx, "proddb", "env_production"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveApp(ctx, store.App{ID: "shop", Name: "shop", CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveApp(ctx, store.App{ID: "elsewhere", Name: "elsewhere", CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"shop", "shop-web"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, AppID: "shop", Image: "img:v1", Port: 80}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SetServiceEnvironment(ctx, "shop-web", "env_production"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "other", AppID: "elsewhere", Image: "img:v1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	token := createTestAgent(t, rt, loginTestSession(t, rt, db)).Token
	agent, err := rt.lookupBearerToken(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	request := func() *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/apps/shop/deploy-spec", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		r.Pattern = "POST /api/v1/apps/{name}/deploy-spec"
		r.SetPathValue("name", "shop")
		c := context.WithValue(r.Context(), tokenIdentityKey{}, agent)
		return r.WithContext(withAgentCall(c, agent))
	}

	if !rt.authorizeDatabaseRefs(httptest.NewRecorder(), request(), "", "devdb") {
		t.Error("a non production database was refused")
	}
	if rt.authorizeDatabaseRefs(httptest.NewRecorder(), request(), "", "proddb") {
		t.Error("a production database was linked")
	}
	member := map[string]bool{"shop": true, "shop-web": true}
	if rt.refuseAgentTargets(httptest.NewRecorder(), request(), "shop", member, []string{"shop-web"}) {
		t.Error("a production group member passed")
	}
	for _, p := range []string{"PUT /api/v1/apps/{name}/project", "PUT /api/v1/databases/{name}/project"} {
		if !slices.Contains(agentBodyTargetRoutes, p) {
			t.Errorf("%s is not treated as a body target", p)
		}
	}
	if err := rt.claimFanoutName(ctx, "shop", "shop-web"); err != nil {
		t.Errorf("own member refused: %v", err)
	}
	if err := rt.claimFanoutName(ctx, "shop", "other"); err == nil {
		t.Error("a push reached another app's service")
	}
}
