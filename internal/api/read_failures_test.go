package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

var errReadFailed = errors.New("read failed")

type failingLabelStore struct{ *store.DB }

func (failingLabelStore) ListNodeLabels(context.Context) (map[string]map[string]string, error) {
	return nil, errReadFailed
}

type failingAppEvents struct{ *store.DB }

func (failingAppEvents) ListAppEvents(context.Context, string, *store.AppEventCursor, time.Time, []string, int) ([]store.AppEvent, error) {
	return nil, errReadFailed
}

type failingDeployAttempts struct{ *store.DB }

func (failingDeployAttempts) ListDeployAttempts(context.Context, string) ([]store.DeployAttempt, error) {
	return nil, errReadFailed
}

type failingAlertIncidents struct{ *store.DB }

func (failingAlertIncidents) ListAlertIncidents(context.Context, time.Time) ([]store.InternalStatusIncident, error) {
	return nil, errReadFailed
}

type failingNodeEvents struct{ *store.DB }

func (failingNodeEvents) ListNodeStatusEvents(context.Context, string, int) ([]store.NodeStatusEvent, error) {
	return nil, errReadFailed
}

func TestNodeLabelReadFailure(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	rt.multiNode = &multiNodeState{store: failingLabelStore{db}}
	for _, path := range []string{
		"/api/v1/nodes?label=env%21%3Dprod",
		"/api/v1/nodes?label=env%3Dprod",
		"/api/v1/deploy-targets",
	} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, path, ""))
		if rec.Code != http.StatusInternalServerError {
			t.Errorf("%s = %d %s, want 500", path, rec.Code, rec.Body.String())
		}
	}
	if _, err := (scaleInSource{rt}).Nodes(t.Context()); !errors.Is(err, errReadFailed) {
		t.Errorf("scale-in nodes err = %v, want %v", err, errReadFailed)
	}
}

func TestIncidentTimeline_FailedSourceReturns500(t *testing.T) {
	cases := map[string]func(*Router, *store.DB){
		"events":      func(rt *Router, db *store.DB) { rt.apps = failingAppEvents{db} },
		"deploys":     func(rt *Router, db *store.DB) { rt.deployAttempts = failingDeployAttempts{db} },
		"alerts":      func(rt *Router, db *store.DB) { rt.incidents = failingAlertIncidents{db} },
		"node events": func(rt *Router, db *store.DB) { rt.nodes = failingNodeEvents{db} },
	}
	for name, breakSource := range cases {
		t.Run(name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			cookie := loginTestSession(t, rt, db)
			seedApp(t, db, "web")
			if name == "node events" {
				rt.apps = appOnNode{db}
			}
			breakSource(rt, db)
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/incident-timeline", ""))
			if rec.Code != http.StatusInternalServerError {
				t.Fatalf("timeline = %d %s, want 500", rec.Code, rec.Body.String())
			}
		})
	}
}

// appOnNode reports every app as placed on a node, so node events are read.
type appOnNode struct{ *store.DB }

func (a appOnNode) GetDesiredService(ctx context.Context, name string) (*store.DesiredService, error) {
	svc, err := a.DB.GetDesiredService(ctx, name)
	if err == nil {
		svc.NodeID = "node-1"
	}
	return svc, err
}
