package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestAgentDailyBudgetHoldsThirdDeploy(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.UpdateAIControlSettings(ctx, "operate", []string{"dev"}, "test"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "devapp", Image: "img:v1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceEnvironment(ctx, "devapp", "env_dev"); err != nil {
		t.Fatal(err)
	}
	admin := loginTestSession(t, rt, db)
	created := createTestAgent(t, rt, admin)
	id, token := created.Agent.ID, created.Token

	if got := apiDo(t, rt, admin, "PUT", "/api/v1/agents/"+id+"/budget", `{"max_deploys_per_day":2,"max_deletes_per_day":0}`); got.Code != http.StatusOK {
		t.Fatalf("set budget = %d %s", got.Code, got.Body.String())
	}
	for i := 0; i < 2; i++ {
		if got := gateDo(rt, "POST", "/api/v1/apps/devapp/deploys", token, `{}`); got.Code == http.StatusTooManyRequests {
			t.Fatalf("deploy %d held too early: %s", i+1, got.Body.String())
		}
	}
	got := gateDo(rt, "POST", "/api/v1/apps/devapp/deploys", token, `{}`)
	if got.Code != http.StatusTooManyRequests || !strings.Contains(got.Body.String(), "daily cap") {
		t.Fatalf("third deploy = %d %s, want 429 daily cap", got.Code, got.Body.String())
	}
	if got := gateDo(rt, "GET", "/api/v1/apps/devapp", token, ""); got.Code == http.StatusTooManyRequests {
		t.Fatalf("a read must not count: %s", got.Body.String())
	}
	b, err := db.GetAgentBudget(ctx, id, agentBudgetDay(time.Now()))
	if err != nil || b.UsedDeploys != 2 || b.MaxDeploysPerDay != 2 {
		t.Fatalf("budget = %+v, %v, want 2 used of 2", b, err)
	}
	// The agent cannot lift its own cap, and another user cannot read it.
	if got := gateDo(rt, "PUT", "/api/v1/agents/"+id+"/budget", token, `{"max_deploys_per_day":0,"max_deletes_per_day":0}`); got.Code == http.StatusOK {
		t.Fatalf("agent lifted its own cap: %s", got.Body.String())
	}
	other := sessionCookieForTest(t, rt, storeUserWithAbilitiesForTest(t, db, "other@example.com", []string{AbilityRead}).ID)
	if got := apiDo(t, rt, other, "GET", "/api/v1/agents/"+id+"/budget", ""); got.Code != http.StatusNotFound {
		t.Fatalf("stranger read = %d, want 404", got.Code)
	}
}
