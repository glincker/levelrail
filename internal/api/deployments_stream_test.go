package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/deploylog"
	"github.com/glincker/levelrail/internal/store"
)

func readStreamEvent(t *testing.T, sc *bufio.Scanner) deploymentEvent {
	t.Helper()
	for sc.Scan() {
		if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
			var ev deploymentEvent
			if err := json.Unmarshal([]byte(data), &ev); err != nil {
				t.Fatalf("decode event: %v", err)
			}
			return ev
		}
	}
	t.Fatalf("stream ended before an event: %v", sc.Err())
	return deploymentEvent{}
}

func TestDeploymentsStreamPreviewLookups(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	recorder := deploylog.NewRecorder(nil, discardLogger())
	rt.deployRecorder = recorder
	fp := newFakePreview(t)
	fp.addOK(t, "web", "dep_web")
	rt.preview = fp

	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "web:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{
		ID: "dep_web", ServiceName: "web", Image: "web:1", Source: store.DeployAttemptSourceImage,
		Status: store.DeployAttemptStatusFailed, StartedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(rt.Handler())
	reqCtx, cancel := context.WithCancel(ctx)
	t.Cleanup(func() {
		cancel()
		srv.Close()
	})
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, srv.URL+"/api/v1/deployments/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	sc := bufio.NewScanner(resp.Body)

	recorder.Start("dep_web")
	recorder.Step("dep_web", "build", "running")

	tests := []struct {
		name        string
		wantType    string
		wantPreview bool
		wantStep    bool
	}{
		{"created event carries the preview url", "created", true, false},
		{"step event skips the preview lookup", "step", false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ev := readStreamEvent(t, sc)
			if ev.Type != tt.wantType {
				t.Fatalf("type = %q, want %q", ev.Type, tt.wantType)
			}
			if got := ev.Deployment.PreviewImageURL != nil; got != tt.wantPreview {
				t.Fatalf("preview set = %v, want %v", got, tt.wantPreview)
			}
			if got := ev.Step != nil; got != tt.wantStep {
				t.Fatalf("step set = %v, want %v", got, tt.wantStep)
			}
		})
	}
}

// openStreamData connects as cookie with SSE accepted and returns the data payloads; it closes when the stream ends.
func openStreamData(t *testing.T, rt *Router, path string, cookie *http.Cookie) <-chan string {
	t.Helper()
	srv := httptest.NewServer(rt.Handler())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(func() {
		cancel()
		srv.Close()
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(cookie)
	req.Header.Set("Accept", "text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s = %d", path, resp.StatusCode)
	}
	out := make(chan string, 16)
	go func() {
		defer close(out)
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				out <- data
			}
		}
	}()
	return out
}

func TestDeploymentsStreamFollowsTheCallersCurrentAbilities(t *testing.T) {
	rt, db := newTestRouter(t)
	recorder := deploylog.NewRecorder(nil, discardLogger())
	rt.deployRecorder = recorder
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "web:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"dep_1", "dep_2"} {
		if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{
			ID: id, ServiceName: "web", Image: "web:1", Source: store.DeployAttemptSourceImage,
			Status: store.DeployAttemptStatusRunning, StartedAt: time.Now().UTC(),
		}); err != nil {
			t.Fatal(err)
		}
	}
	u := storeUserWithAbilitiesForTest(t, db, "dev@example.com", []string{AbilityRead})
	data := openStreamData(t, rt, "/api/v1/deployments/stream", sessionCookieForTest(t, rt, u.ID))

	recorder.Start("dep_1")
	if got, ok := <-data; !ok || !strings.Contains(got, "dep_1") {
		t.Fatalf("first event = %q, open %v", got, ok)
	}
	if err := db.UpdateUserAbilities(ctx, u.ID, []string{}); err != nil {
		t.Fatal(err)
	}
	recorder.Start("dep_2")
	select {
	case got, ok := <-data:
		if ok {
			t.Fatalf("event sent without read access: %s", got)
		}
	case <-time.After(300 * time.Millisecond):
	}
}

// switchedPolicies fails policy lookups once broken is set.
type switchedPolicies struct {
	PolicyStore
	broken atomic.Bool
}

func (p *switchedPolicies) ListPoliciesForPrincipal(ctx context.Context, principalType, principalID string) ([]store.Policy, error) {
	if p.broken.Load() {
		return nil, errors.New("policy lookup unavailable")
	}
	return p.PolicyStore.ListPoliciesForPrincipal(ctx, principalType, principalID)
}

func TestStreamsCloseWhenTheCallerCannotBeResolved(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name, path string
		// prepare returns what makes the stream resolve its caller again.
		prepare func(t *testing.T, f *teamFixture) func()
	}{
		{"deployments", "/api/v1/deployments/stream", func(t *testing.T, f *teamFixture) func() {
			f.rt.deployRecorder = deploylog.NewRecorder(nil, discardLogger())
			if err := f.db.SaveDeployAttempt(ctx, store.DeployAttempt{
				ID: "dep_a", ServiceName: appA, Image: "nginx:1", Source: store.DeployAttemptSourceImage,
				Status: store.DeployAttemptStatusRunning, StartedAt: time.Now().UTC(),
			}); err != nil {
				t.Fatal(err)
			}
			return func() { f.rt.deployRecorder.Start("dep_a") }
		}},
		{"domains watch", "/api/v1/domains/watch", func(_ *testing.T, f *teamFixture) func() {
			f.rt.dnsWatcher = newTestDNSWatcher(f)
			return func() { f.rt.dnsWatcher.Register(ctx, appA, "a.example.test") }
		}},
		{"changes", "/api/v1/events/changes", func(_ *testing.T, f *teamFixture) func() {
			return func() { f.rt.changes.Publish(changeApps, "c-unowned") }
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newTeamFixture(t)
			nudge := tt.prepare(t, f)
			policies := &switchedPolicies{PolicyStore: f.rt.policies}
			f.rt.policies = policies
			cookie := f.cookies[store.TeamRoleOwner]
			ended := openTestStream(t, f.rt, tt.path, http.Header{"Cookie": {cookie.String()}})
			policies.broken.Store(true)
			nudge()
			waitClosed(t, ended, tt.name)
		})
	}
}
