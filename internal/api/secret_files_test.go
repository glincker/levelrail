package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func TestHandleSetSecretDelivery(t *testing.T) {
	rt, db := newTestRouter(t)
	rt.secretFilesHost = func() error { return nil }
	cookie := loginTestSession(t, rt, db)
	svc := store.DesiredService{Name: "web", Image: "img:v1", Port: 80, SecretEnv: []store.SecretEnvRef{{Name: "TOKEN"}}}
	if err := db.SaveDesiredService(context.Background(), svc); err != nil {
		t.Fatalf("seed: %v", err)
	}
	call := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
		return rec
	}

	if rec := call(http.MethodPut, "/api/v1/apps/web/secrets/NOPE/delivery", `{"file":true}`); rec.Code != http.StatusConflict {
		t.Fatalf("unknown key: status = %d", rec.Code)
	}
	if rec := call(http.MethodPut, "/api/v1/apps/web/secrets/TOKEN/delivery", `{"file":true}`); rec.Code != http.StatusNoContent {
		t.Fatalf("set: status = %d body = %s", rec.Code, rec.Body)
	}
	if rec := call(http.MethodGet, "/api/v1/apps/web/secret-files", ""); !strings.Contains(rec.Body.String(), `"TOKEN"`) {
		t.Errorf("list = %d %s", rec.Code, rec.Body)
	}
}

func TestSecretFileDeliveryOnAHostThatCannot(t *testing.T) {
	rt, db := newTestRouter(t)
	rt.secretFilesHost = func() error { return errors.New("file delivery of secrets needs a Linux host") }
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	svc := store.DesiredService{Name: "web", Image: "img:v1", Port: 80, SecretEnv: []store.SecretEnvRef{{Name: "TOKEN"}}}
	if err := db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatalf("seed: %v", err)
	}
	call := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
		return rec
	}

	rec := call(http.MethodPut, "/api/v1/apps/web/secrets/TOKEN/delivery", `{"file":true}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "needs a Linux host") {
		t.Fatalf("on: status = %d body = %s", rec.Code, rec.Body)
	}
	if rec := call(http.MethodPut, "/api/v1/apps/web/secrets/TOKEN/delivery", `{"file":false}`); rec.Code != http.StatusNoContent {
		t.Fatalf("off: status = %d body = %s", rec.Code, rec.Body)
	}

	// A flag saved before the refusal existed: the restart must not read as succeeded.
	if _, err := db.SetServiceSecretFileEnv(ctx, "web", "TOKEN", true); err != nil {
		t.Fatalf("seed file delivery: %v", err)
	}
	if rec := call(http.MethodPost, "/api/v1/apps/web/restart", ""); rec.Code >= http.StatusBadRequest {
		t.Fatalf("restart: status = %d body = %s", rec.Code, rec.Body)
	}
	attempts, err := db.ListDeployAttempts(ctx, "web")
	if err != nil || len(attempts) != 1 {
		t.Fatalf("attempts = %v, %v", attempts, err)
	}
	if a := attempts[0]; a.Status != store.DeployAttemptStatusFailed || !strings.Contains(a.Error, "needs a Linux host") {
		t.Errorf("attempt = %s %q", a.Status, a.Error)
	}
	why := call(http.MethodGet, "/api/v1/apps/web/diagnose", "").Body.String()
	if !strings.Contains(why, "needs a Linux host") || strings.Contains(why, "container_crashed") || strings.Contains(why, "volume") {
		t.Errorf("diagnose = %s", why)
	}
}

func TestSecretFileDeliveryRefusedWhereTheAppCouldNotStart(t *testing.T) {
	cases := []struct {
		name   string
		node   string
		pinger fakeSecurityPinger
		want   string
	}{
		{name: "remote node", node: "node-2", want: "remote node"},
		{name: "rootless engine", pinger: fakeSecurityPinger{sec: docker.DaemonSecurity{Rootless: true}}, want: "rootless"},
		{name: "userns engine", pinger: fakeSecurityPinger{sec: docker.DaemonSecurity{UsernsRemap: true}}, want: "rootless"},
		{name: "engine unreadable", pinger: fakeSecurityPinger{err: errors.New("down")}, want: "could not be checked"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			rt.secretFilesHost = func() error { return nil }
			rt.dockerPinger = tc.pinger
			cookie := loginTestSession(t, rt, db)
			svc := store.DesiredService{Name: "web", Image: "img:v1", Port: 80, SecretEnv: []store.SecretEnvRef{{Name: "TOKEN"}}}
			if err := db.SaveDesiredService(context.Background(), svc); err != nil {
				t.Fatalf("seed: %v", err)
			}
			if tc.node != "" {
				if err := db.UpdateServiceNode(context.Background(), "web", tc.node); err != nil {
					t.Fatalf("place on node: %v", err)
				}
			}
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/secrets/TOKEN/delivery", `{"file":true}`))
			if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), tc.want) {
				t.Fatalf("status = %d %s, want 409 %q", rec.Code, rec.Body, tc.want)
			}
		})
	}
}
