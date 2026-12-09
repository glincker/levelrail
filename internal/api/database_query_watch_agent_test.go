package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestAgentAccessRefusalForWatchRuns(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "shop", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetDatabaseEnvironment(ctx, "shop", "env_dev"); err != nil {
		t.Fatal(err)
	}
	req := agentRequest{Ability: AbilityReadSensitive, Method: http.MethodPost, Pattern: watchQueryPattern, ResourceKind: "database", ResourceName: "shop"}
	approved := &store.APIToken{ID: "t1", AgentID: "agt_x", AgentName: "coder", AgentProduction: true}
	unapproved := &store.APIToken{ID: "t2", AgentID: "agt_x", AgentName: "coder"}
	cases := []struct {
		name  string
		mode  string
		kinds []string
		rec   *store.APIToken
		want  bool
	}{
		{"operate and dev allowed", "operate", []string{"dev"}, approved, true},
		{"mode off", "off", []string{"dev"}, approved, false},
		{"mode observe", "observe", []string{"dev"}, approved, false},
		{"env kind not allowed", "operate", []string{"production"}, approved, false},
	}
	for _, c := range cases {
		if err := db.UpdateAIControlSettings(ctx, c.mode, c.kinds, "test"); err != nil {
			t.Fatal(err)
		}
		rt.aiControlCache.invalidate()
		reason, err := rt.agentAccessRefusal(ctx, c.rec, req)
		if err != nil || (reason == "") != c.want {
			t.Errorf("%s: reason %q err %v, want allowed %v", c.name, reason, err, c.want)
		}
	}
	if err := db.UpdateAIControlSettings(ctx, "operate", []string{"dev", "production", "custom"}, "test"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetDatabaseEnvironment(ctx, "shop", "env_production"); err != nil {
		t.Fatal(err)
	}
	rt.aiControlCache.invalidate()
	if reason, err := rt.agentAccessRefusal(ctx, unapproved, req); err != nil || reason == "" {
		t.Errorf("unapproved agent on production: reason %q err %v, want refusal", reason, err)
	}
}
