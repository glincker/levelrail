package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/imageupdate"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

type fakeManifests struct{ err error }

func (f fakeManifests) ManifestDigest(context.Context, string, *docker.RegistryAuth) (string, error) {
	return "", f.err
}

func TestImageCheckOnUpdate(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name   string
		err    error
		status int
		body   string
		stored string
	}{
		{"missing tag", imageupdate.ErrImageNotFound, http.StatusUnprocessableEntity, "image_not_found", "acme/web:1"},
		{"unreachable registry", imageupdate.ErrRegistryRequest, http.StatusOK, `"warning"`, "acme/web:2"},
		{"found", nil, http.StatusOK, "", "acme/web:2"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rt, db := newTestRouter(t)
			WithImageCheck(fakeManifests{tt.err})(rt)
			cookie := loginTestSession(t, rt, db)
			if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "web", Image: "acme/web:1", Port: 3000}); err != nil {
				t.Fatalf("seed: %v", err)
			}
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web", `{"image":"acme/web:2","port":3000}`))
			if rec.Code != tt.status || !strings.Contains(rec.Body.String(), tt.body) {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
			}
			svc, err := db.GetDesiredService(context.Background(), "web")
			if err != nil || svc.Image != tt.stored {
				t.Fatalf("stored = %+v, %v", svc, err)
			}
		})
	}
}

func TestRolloutStateKeepsReadyWhilePreviousServes(t *testing.T) {
	t.Parallel()
	svc := store.DesiredService{Name: "web", Image: "acme/web:2"}
	pending := []reconcile.Condition{{Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionFalse, Reason: readinessPendingReason}}
	next := desiredServiceContainerNames(svc)[0]
	for _, tt := range []struct {
		name, container, ready, rollout string
	}{
		{"previous running", "web-01234567", "true", rolloutUpdating},
		{"only the new one", next, "false", ""},
		{"another app", "web-api-01234567", "false", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fake := &fakeExecAppRuntime{listByPrefixResult: []docker.ContainerState{{Name: tt.container, Running: true}}}
			rt, _ := newTestRouter(t)
			WithExecRuntime(func(string) (docker.Runtime, error) { return fake, nil })(rt)
			s := &appListSummary{Ready: "false"}
			rt.applyRolloutState(context.Background(), s, svc, pending)
			if s.Ready != tt.ready || s.Rollout != tt.rollout {
				t.Fatalf("ready = %q, rollout = %q", s.Ready, s.Rollout)
			}
		})
	}
}
