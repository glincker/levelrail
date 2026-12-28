package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/store"
)

func TestAuthorizeServiceNames_AgentLimitsCoverNamedServices(t *testing.T) {
	experimental.Set(experimental.AIControl)
	t.Cleanup(func() { experimental.Set(experimental.All()...) })
	for name, tc := range map[string]struct {
		body, token string
		refused     bool
	}{
		"single name outside the limit":  {deploySpecSecretBody("prodapp", "web"), "agent-write", true},
		"group member outside the limit": {deploySpecSecretBody("", "api"), "agent-write", true},
		"new name":                       {deploySpecSecretBody("", "worker"), "agent-write", false},
		"not an agent":                   {deploySpecSecretBody("prodapp", "web"), "human-root", false},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db, tokens := gateFixture(t, store.AIControlModeOperate, []string{"dev"})
			rt.builder, rt.fetch = &fakeBuilder{}, newFakeFetch("/tmp/checkout", nil).fetch
			seedAppGroup(t, db, "devapp", "")
			linkService(t, db, "devapp", "devapp")
			seedApp(t, db, "devapp-api")
			linkService(t, db, "devapp-api", "devapp")
			if err := db.SetServiceEnvironment(context.Background(), "devapp-api", "env_production"); err != nil {
				t.Fatal(err)
			}
			rec := gateDo(rt, http.MethodPost, "/api/v1/apps/devapp/deploy-spec", tokens[tc.token], tc.body)
			refused := rec.Code == http.StatusForbidden && strings.Contains(rec.Body.String(), msgAgentEnvLimit)
			if refused != tc.refused {
				t.Fatalf("deploy = %d %s, want refused %v", rec.Code, rec.Body.String(), tc.refused)
			}
		})
	}
}

func setServiceProject(t *testing.T, db *store.DB, service, project string) {
	t.Helper()
	ctx := context.Background()
	if _, err := db.GetProject(ctx, project); err != nil {
		if err := db.SaveProject(ctx, store.Project{ID: project, Name: project, CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.UpdateServiceProject(ctx, service, project); err != nil {
		t.Fatal(err)
	}
}

// Without a path name, the app's own service is checked like any other.
func TestAuthorizeServiceNames_AgentLimitsCoverAppWithoutPathName(t *testing.T) {
	experimental.Set(experimental.AIControl)
	t.Cleanup(func() { experimental.Set(experimental.All()...) })
	for app, want := range map[string]bool{"devapp": true, "prodapp": false} {
		rt, _, tokens := gateFixture(t, store.AIControlModeOperate, []string{"dev"})
		rec := httptest.NewRecorder()
		req := bearerRequest(http.MethodPost, "/api/v1/apps/import-bundle", "", tokens["agent-write"])
		if got := rt.authorizeServiceNames(rec, req, app, []string{app}); got != want {
			t.Errorf("%s: allowed = %v %s, want %v", app, got, rec.Body.String(), want)
		}
	}
}

type brokenServiceLookup struct{ AppStore }

func (brokenServiceLookup) GetDesiredService(context.Context, string) (*store.DesiredService, error) {
	return nil, errors.New("database is locked")
}

func TestClaimFanoutName_ExistingService(t *testing.T) {
	for name, tc := range map[string]struct {
		service, group, project string
		broken, ok              bool
	}{
		"member of this app":          {service: "shop-web", group: "shop", ok: true},
		"the app itself":              {service: "shop", ok: true},
		"ungrouped in the same owner": {service: "shop-web", ok: true},
		"ungrouped in another owner":  {service: "shop-web", project: "proj_other"},
		"member of another app":       {service: "shop-web", group: "other"},
		"lookup failure":              {service: "shop-web", group: "shop", broken: true},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			seedApp(t, db, tc.service)
			if tc.project != "" {
				setServiceProject(t, db, tc.service, tc.project)
			}
			if tc.group != "" {
				seedAppGroup(t, db, tc.group, "")
				linkService(t, db, tc.service, tc.group)
			}
			if tc.broken {
				rt.apps = brokenServiceLookup{rt.apps}
			}
			if err := rt.claimFanoutName(context.Background(), "shop", tc.service); (err == nil) != tc.ok {
				t.Fatalf("claim = %v, want ok %v", err, tc.ok)
			}
		})
	}
}

// checkingBuilder runs the service check the way the real pipeline does.
type checkingBuilder struct{ *fakeBuilder }

func (b checkingBuilder) DeploySpec(ctx context.Context, req deploy.MultiRequest, progress func(string, build.ProgressEvent)) ([]deploy.ServiceOutcome, error) {
	names := make([]string, 0, len(req.Services))
	for key := range req.Services {
		names = append(names, req.AppName+"-"+key)
	}
	if err := req.CheckServices(ctx, names); err != nil {
		return nil, fmt.Errorf("%w: %w", deploy.ErrServicesRefused, err)
	}
	return b.fakeBuilder.DeploySpec(ctx, req, progress)
}

func TestWebhookFanout_ExistingSiblingMustBelongToApp(t *testing.T) {
	for name, tc := range map[string]struct {
		member  bool
		refused bool
	}{
		"own member":                 {member: true},
		"ungrouped in another owner": {refused: true},
	} {
		t.Run(name, func(t *testing.T) {
			rt, fb, db := siblingFanoutFixture(t, "", true)
			rt.builder = checkingBuilder{fb}
			if tc.member {
				seedAppGroup(t, db, "web", "")
				linkService(t, db, "web-api", "web")
			} else {
				setServiceProject(t, db, "web-api", "proj_1")
			}
			rec := pushSiblingFanout(rt)
			refused := rec.Code == http.StatusConflict && strings.Contains(rec.Body.String(), "web-api already exists")
			if refused != tc.refused || (fb.multiCalls == 0) != tc.refused {
				t.Fatalf("push = %d %s, deploys = %d, want refused %v", rec.Code, rec.Body.String(), fb.multiCalls, tc.refused)
			}
		})
	}
}
