package api

import (
	"context"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/dockerguard"
	"github.com/glincker/levelrail/internal/store"
)

func charDevices() *dockerguard.DeviceFS {
	char := fstest.MapFS{"c": {Mode: fs.ModeDevice | fs.ModeCharDevice}}
	return &dockerguard.DeviceFS{
		EvalSymlinks: func(p string) (string, error) { return p, nil },
		Stat:         func(string) (fs.FileInfo, error) { return char.Stat("c") },
	}
}

func TestAppDevices_AdminGrantAndRevoke(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	rt.deviceFS = charDevices()
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")
	do := func(method, target, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, target, body))
		return rec
	}
	const url = "/api/v1/apps/web/devices"

	for _, bad := range []string{"/dev/sda", "/dev/mem", "/dev", "/dev/video0/../sda", ""} {
		if rec := do(http.MethodPut, url, `{"path":"`+bad+`"}`); rec.Code != http.StatusBadRequest {
			t.Errorf("grant %q = %d, want 400", bad, rec.Code)
		}
	}
	for range 2 {
		if rec := do(http.MethodPut, url, `{"path":"/dev/ttyUSB0"}`); rec.Code != http.StatusOK {
			t.Fatalf("grant = %d: %s", rec.Code, rec.Body.String())
		}
	}
	grants, err := db.ListDeviceGrants(context.Background(), "web")
	if err != nil || len(grants) != 1 {
		t.Fatalf("grants = %v, %v; want one", grants, err)
	}
	entries, err := db.ListAuditEntries(context.Background(), 50, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	granted := 0
	for _, e := range entries {
		if e.Action == auditActionDeviceGranted {
			granted++
		}
	}
	if granted != 1 {
		t.Errorf("grant audit rows = %d, want 1", granted)
	}
	if rec := do(http.MethodGet, url, ""); !strings.Contains(rec.Body.String(), `"active":true`) {
		t.Errorf("list = %s", rec.Body.String())
	}
	if rec := do(http.MethodDelete, url+"?path=/dev/ttyUSB0", ""); rec.Code != http.StatusOK {
		t.Fatalf("revoke = %d: %s", rec.Code, rec.Body.String())
	}
	if grants, _ = db.ListDeviceGrants(context.Background(), "web"); len(grants) != 0 {
		t.Fatalf("grants after revoke = %v", grants)
	}

	do(http.MethodPut, url, `{"path":"/dev/video0"}`)
	rt.localNodeID = "elsewhere"
	if err := db.UpdateServiceNode(context.Background(), "web", "other"); err != nil {
		t.Fatal(err)
	}
	if rec := do(http.MethodPut, url, `{"path":"/dev/ttyACM0"}`); rec.Code != http.StatusConflict {
		t.Errorf("grant on another node = %d, want 409", rec.Code)
	}
	if rec := do(http.MethodGet, url, ""); !strings.Contains(rec.Body.String(), `"active":false`) {
		t.Errorf("list after move = %s", rec.Body.String())
	}
	if err := db.DeleteDesiredService(context.Background(), "web"); err != nil {
		t.Fatal(err)
	}
	if grants, _ = db.ListDeviceGrants(context.Background(), "web"); len(grants) != 0 {
		t.Fatalf("grants after app delete = %v", grants)
	}
}

func TestAppDevices_RefusesNonAdmins(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	rt.deviceFS = charDevices()
	ctx := context.Background()
	seedApp(t, db, "web")
	member := storeUserWithAbilitiesForTest(t, db, "member@example.com", []string{AbilityRead, AbilityWrite, AbilityWriteSensitive})
	cookie := sessionCookieForTest(t, rt, member.ID)
	tokens := map[string]store.APIToken{
		"write token": {ID: "t_write", Abilities: []string{AbilityRead, AbilityWrite}},
		"agent token": {ID: "t_agent", Abilities: []string{AbilityRoot}, AgentName: "bot"},
	}
	// An allow policy lets the member past the route's ability check, never past the admin check.
	policyID, err := store.NewPolicyID()
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SavePolicy(ctx, store.Policy{ID: policyID, Name: "devices", Document: `{"Statement":[{"Effect":"Allow","Action":["root"],"Resource":["app:web"]}]}`}); err != nil {
		t.Fatal(err)
	}
	attachID, err := store.NewPolicyAttachmentID()
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, attachID, policyID, store.PrincipalTypeUser, member.ID); err != nil {
		t.Fatal(err)
	}
	secrets := map[string]string{}
	for name, tok := range tokens {
		secrets[name] = "secret-" + tok.ID
		tok.Name, tok.TokenHash = tok.ID, hashToken(secrets[name])
		if err := db.SaveAPIToken(ctx, tok); err != nil {
			t.Fatal(err)
		}
	}
	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		reqs := map[string]*http.Request{
			"member session": authedRequest(t, cookie, method, "/api/v1/apps/web/devices?path=/dev/video0", `{"path":"/dev/video0"}`),
		}
		for name, secret := range secrets {
			req := httptest.NewRequest(method, "/api/v1/apps/web/devices?path=/dev/video0", strings.NewReader(`{"path":"/dev/video0"}`))
			req.Header.Set("Authorization", "Bearer "+secret)
			reqs[name] = req
		}
		for name, req := range reqs {
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, req)
			if name == "member session" && !strings.Contains(rec.Body.String(), "only an instance admin") {
				t.Errorf("%s %s: refused before the admin check: %s", name, method, rec.Body.String())
			}
			if rec.Code != http.StatusForbidden {
				t.Errorf("%s %s = %d, want 403: %s", name, method, rec.Code, rec.Body.String())
			}
		}
	}
	if grants, _ := db.ListDeviceGrants(ctx, "web"); len(grants) != 0 {
		t.Fatalf("grants = %v, want none", grants)
	}
}

type attachedRuntime struct{ docker.Runtime }

func (attachedRuntime) ListByPrefix(context.Context, string) ([]docker.ContainerState, error) {
	return []docker.ContainerState{{ID: "1", Name: "web-01234567", Running: true}}, nil
}

func (attachedRuntime) InspectDevices(context.Context, string) ([]string, error) {
	return []string{"/dev/ttyUSB0"}, nil
}

func TestAppDevices_ShowsRevokedStillAttachedAndRefusesLinkedAgent(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	rt.deviceFS = charDevices()
	rt.execRuntime = func(string) (docker.Runtime, error) { return attachedRuntime{}, nil }
	ctx := context.Background()
	seedApp(t, db, "web")
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/apps/web/devices", ""))
	if !strings.Contains(rec.Body.String(), `"still_attached":true`) {
		t.Errorf("list = %d %s, want the lingering device", rec.Code, rec.Body.String())
	}

	owner := storeUserWithAbilitiesForTest(t, db, "owner@example.com", []string{AbilityRoot})
	tok := store.APIToken{ID: "t_linked", Name: "linked", TokenHash: hashToken("linked-secret"), Abilities: []string{AbilityRoot}, OwnerUserID: owner.ID}
	if err := db.SaveAPIToken(ctx, tok); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveAgent(ctx, store.Agent{ID: "a1", OwnerUserID: owner.ID, Name: "bot", Status: store.AgentStatusActive,
		CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := db.LinkAgentToken(ctx, tok.ID, "a1"); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPut, "/api/v1/apps/web/devices", nil)
	req.Header.Set("Authorization", "Bearer linked-secret")
	if ok, err := rt.deviceGrantAllowed(req); ok || err != nil {
		t.Errorf("linked agent token allowed = %v, %v", ok, err)
	}
}
