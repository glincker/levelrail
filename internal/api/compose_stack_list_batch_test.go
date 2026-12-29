package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/reconcile"
)

type composeBatchDeploys struct {
	DeployStore
	calls int
}

func (c *composeBatchDeploys) GetConditionsForControllers(ctx context.Context, names []string) (map[string][]reconcile.Condition, error) {
	c.calls++
	return c.DeployStore.GetConditionsForControllers(ctx, names)
}

func TestListComposeStacksLoadsConditionsOnce(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	composeDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/one/compose", stackV2, http.StatusOK)
	composeDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/two/compose", stackV2, http.StatusOK)
	deploys := &composeBatchDeploys{DeployStore: rt.deploys}
	rt.deploys = deploys

	var got struct {
		Stacks []composeStackListItem `json:"stacks"`
	}
	if err := json.Unmarshal(composeDo(t, rt, cookie, http.MethodGet, "/api/v1/compose", "", http.StatusOK), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Stacks) != 2 || got.Stacks[0].Services != 3 || got.Stacks[1].Services != 3 {
		t.Fatalf("stacks = %+v", got.Stacks)
	}
	if deploys.calls != 1 {
		t.Fatalf("condition reads = %d, want 1", deploys.calls)
	}
}
