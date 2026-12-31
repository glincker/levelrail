package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/preflight"
	"github.com/glincker/levelrail/internal/store"
)

func TestHandlePreflightNew_RequiredEnvAndMounts(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	body := `{"name":"web","required_env":["DATABASE_URL"],"env_keys":[],"bind_mounts":["/proc/x"]}`
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/preflight", body))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body = %s", rec.Code, rec.Body.String())
	}
	var rep preflight.Report
	if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
		t.Fatalf("decode: %v", err)
	}
	statuses := map[string]preflight.Status{}
	for _, c := range rep.Checks {
		statuses[c.ID] = c.Status
	}
	if rep.Status != preflight.StatusFail || statuses["env"] != preflight.StatusFail || statuses["mounts"] != preflight.StatusFail {
		t.Fatalf("report = %+v", rep)
	}
}

func TestHandlePreflightApp(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/ghost/preflight", ""))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing app status = %d", rec.Code)
	}

	svc := store.DesiredService{Name: "web", Image: "", Port: 3000, Env: map[string]string{"API_KEY": ""}}
	if err := db.SaveDesiredService(context.Background(), svc); err != nil {
		t.Fatalf("seed: %v", err)
	}
	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/preflight", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body = %s", rec.Code, rec.Body.String())
	}
	var rep preflight.Report
	if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
		t.Fatalf("decode: %v", err)
	}
	found := false
	for _, c := range rep.Checks {
		if c.ID == "env" && c.Status == preflight.StatusFail {
			found = true
		}
	}
	if !found {
		t.Fatalf("an env var declared with an empty value should fail: %+v", rep)
	}
}

func TestHandleDiagnoseApp_TypedCauseFromLogs(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()

	res := &store.ServiceResources{MemoryBytes: 256 << 20}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "levelrail/web:1", Port: 3000, Resources: res}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	base := time.Now().UTC().Truncate(time.Millisecond)
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{
		ID: "dep_1", ServiceName: "web", Image: "levelrail/web:1",
		Source: store.DeployAttemptSourceImage,
		Status: store.DeployAttemptStatusRunning, StartedAt: base,
	}); err != nil {
		t.Fatalf("seed attempt: %v", err)
	}
	if err := db.FinishDeployAttempt(ctx, "dep_1", store.DeployAttemptStatusFailed, base.Add(time.Minute), "container exited: Error: DATABASE_URL is not set"); err != nil {
		t.Fatalf("finish attempt: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/diagnose", ""))
	var got diagnosisResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.Causes) == 0 || got.Causes[0].Code != "MISSING_ENV" {
		t.Fatalf("causes = %+v", got.Causes)
	}
}

func TestPreflightHostPortUsesSaveHolders(t *testing.T) {
	prev := hostListeningPorts
	hostListeningPorts = func() []int { return []int{25003} }
	t.Cleanup(func() { hostListeningPorts = prev })

	rt, db := newTestRouter(t)
	ctx := context.Background()
	pinned := 25001
	for _, s := range []store.DesiredService{
		{Name: "pinned", Port: 80, HostPort: &pinned},
		{Name: "pub", Port: 80, PublishedPorts: []store.PublishedPort{{HostPort: 25002, ContainerPort: 80}}},
	} {
		if err := db.SaveDesiredService(ctx, s); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	all := func(portHolder) bool { return true }
	none := func(portHolder) bool { return false }
	for _, tc := range []struct {
		port     int
		existing *store.DesiredService
		visible  func(portHolder) bool
		want     string
	}{
		{25001, nil, all, "app pinned"},
		{25001, nil, none, "another app"},
		{25002, nil, all, "app pub"},
		{25003, nil, all, "a process on this host"},
		{25001, &store.DesiredService{Name: "pinned", HostPort: &pinned}, all, ""},
	} {
		got, inUse, err := rt.hostPortHolder(ctx, "", tc.port, tc.existing, tc.visible, true)
		if err != nil || got != tc.want || inUse != (tc.want != "") {
			t.Errorf("port %d: %q %v %v, want %q", tc.port, got, inUse, err, tc.want)
		}
	}
}

type volumeListingPruner struct{ DockerPruner }

func (volumeListingPruner) LocalImageVolumes(context.Context, string) ([]string, error) {
	return []string{"/var/lib/private"}, nil
}

// A tenant must not learn what listens on the server, its figures, or what its local images declare.
func TestHandlePreflight_HidesHostDetailsFromTenants(t *testing.T) {
	f := newTeamFixture(t)
	f.rt.dockerPruner = volumeListingPruner{}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	dialed := ln.Addr().(*net.TCPAddr).Port
	const listed, idle = 25003, 25004
	prev := hostListeningPorts
	hostListeningPorts = func() []int { return []int{listed} }
	t.Cleanup(func() { hostListeningPorts = prev })

	tenant := f.cookies[store.TeamRoleDeveloper]
	root := sessionCookieForTest(t, f.rt, storeUserWithAbilitiesForTest(t, f.db, "root@example.com", []string{AbilityRoot}).ID)
	run := func(cookie *http.Cookie, port int) map[string]preflight.Check {
		t.Helper()
		body := fmt.Sprintf(`{"name":"fresh","project_id":%q,"environment_id":%q,"host_port":%d}`, projA, envA, port)
		rec := serve(f.rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/preflight", body))
		if rec.Code != http.StatusOK {
			t.Fatalf("preflight = %d %s", rec.Code, rec.Body.String())
		}
		var rep preflight.Report
		if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
			t.Fatal(err)
		}
		out := map[string]preflight.Check{}
		for _, c := range rep.Checks {
			out[c.ID] = c
		}
		return out
	}

	want := run(tenant, idle)["host_port"]
	if want.Status != preflight.StatusWarn {
		t.Errorf("idle port for a tenant = %+v, want a warning", want)
	}
	for _, port := range []int{dialed, listed} {
		got := run(tenant, port)["host_port"]
		if got.Status != want.Status || got.Reason != want.Reason {
			t.Errorf("port %d for a tenant = %s %q, an idle one = %s %q", port, got.Status, got.Reason, want.Status, want.Reason)
		}
		if got := run(root, port)["host_port"]; got.Status != preflight.StatusFail {
			t.Errorf("port %d for root = %+v, want a failure", port, got)
		}
	}
	visible := func(portHolder) bool { return true }
	if env := f.rt.preflightEnv(preflight.Request{}, nil, visible, false); env.ImageVolumes != nil || !env.HideHostNumbers {
		t.Error("a tenant gets the image volumes or the host figures")
	}
	if env := f.rt.preflightEnv(preflight.Request{}, nil, visible, true); env.ImageVolumes == nil || env.HideHostNumbers {
		t.Error("an instance member lost the image volumes or the host figures")
	}
}

// The report spells out policy rules, so a scope the caller cannot read is refused as unknown.
func TestHandlePreflightNew_RefusesForeignScope(t *testing.T) {
	f := newTeamFixture(t)
	member := f.cookies[store.TeamRoleDeveloper]
	root := sessionCookieForTest(t, f.rt, storeUserWithAbilitiesForTest(t, f.db, "root@example.com", []string{AbilityRoot}).ID)
	for _, tc := range []struct {
		name, project, environment string
		cookie                     *http.Cookie
		want                       int
		msg                        string
	}{
		{"foreign project", projB, "", member, http.StatusBadRequest, "unknown project_id"},
		{"foreign environment", "", envB, member, http.StatusBadRequest, "unknown environment_id"},
		{"foreign environment under own project", projA, envB, member, http.StatusBadRequest, "unknown environment_id"},
		{"missing project", "proj_gone", "", root, http.StatusBadRequest, "unknown project_id"},
		{"missing environment", "", "env_gone", root, http.StatusBadRequest, "unknown environment_id"},
		{"environment of another project", projB, envA, root, http.StatusBadRequest, "unknown environment_id"},
		{"own scope", projA, envA, member, http.StatusOK, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := `{"name":"fresh","project_id":"` + tc.project + `","environment_id":"` + tc.environment + `"}`
			rec := serve(f.rt, authedRequest(t, tc.cookie, http.MethodPost, "/api/v1/preflight", body))
			if rec.Code != tc.want || !strings.Contains(rec.Body.String(), tc.msg) {
				t.Fatalf("preflight = %d %s, want %d %q", rec.Code, rec.Body.String(), tc.want, tc.msg)
			}
		})
	}
}
