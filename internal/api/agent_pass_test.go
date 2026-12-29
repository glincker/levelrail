package api

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type fakePassStore struct {
	AgentStore
	apps []string
}

func (f fakePassStore) AgentPassApps(context.Context, string) ([]string, error) { return f.apps, nil }

func TestAgentPassRefusal(t *testing.T) {
	rt := &Router{agents: fakePassStore{apps: []string{"web"}}}
	agent := &store.APIToken{AgentID: "agt_1"}
	cases := []struct {
		pattern, app, ability string
		refused               bool
	}{
		{"POST /api/v1/apps/{name}/deploys", "web", AbilityDeploy, false},
		{"POST /api/v1/apps/{name}/deploys", "api", AbilityDeploy, true},
		{"POST /api/v1/apps", "", AbilityWrite, true},
		{"POST /api/v1/databases/{name}/query/write", "web", AbilityWrite, true},
		{"POST /api/v1/apps/{name}/clone", "web", AbilityWrite, true},
		{"PUT /api/v1/apps/{name}/project", "web", AbilityWrite, true},
		{"POST /api/v1/apps/{name}/save-as-template", "web", AbilityWrite, true},
		{"POST /api/v1/apps/{name}/connections", "web", AbilityWrite, true},
		{"PUT /api/v1/apps/{name}/database", "web", AbilityWrite, true},
		{"PUT /api/v1/apps/{name}/follow", "api", AbilityRead, true},
		{"DELETE /api/v1/apps/{name}/follow", "api", AbilityRead, true},
		{"POST /api/v1/saved-views", "", AbilityRead, true},
		{"POST /api/v1/apps/{name}/preflight", "api", AbilityRead, false},
		{"GET /api/v1/apps/{name}", "api", AbilityRead, false},
		{"GET /api/v1/apps/{name}/terminal", "web", AbilityRoot, true},
	}
	for _, tc := range cases {
		t.Run(tc.pattern+" "+tc.app, func(t *testing.T) {
			method, _, _ := strings.Cut(tc.pattern, " ")
			got, err := rt.agentPassRefusal(context.Background(), agent, agentRequest{
				Method: method, Pattern: tc.pattern, ResourceName: tc.app, Ability: tc.ability,
			})
			if err != nil || (got != "") != tc.refused {
				t.Fatalf("refusal = %q, %v; want refused %v", got, err, tc.refused)
			}
		})
	}
}

func TestAgentLifetime(t *testing.T) {
	if got, err := agentLifetime(0, 3, 30, 90); err != nil || got != 3*time.Hour {
		t.Fatalf("hours = %v, %v", got, err)
	}
	if got, err := agentLifetime(0, 0, 30, 90); err != nil || got != 720*time.Hour {
		t.Fatalf("default = %v, %v", got, err)
	}
	for _, bad := range [][2]int{{1, 1}, {91, 0}, {0, 90*24 + 1}, {0, -1}} {
		if _, err := agentLifetime(bad[0], bad[1], 30, 90); err == nil {
			t.Errorf("days %d hours %d accepted", bad[0], bad[1])
		}
	}
}
