package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	coreapi "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/internal/link"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

func serverLinksDenyFeature() authzDenyFeature {
	return authzDenyFeature{
		name:  "server links",
		match: func(_, p string) bool { return strings.HasPrefix(p, "/api/v1/server-links") },
		routes: []authzDenyRoute{
			{http.MethodGet, "/api/v1/server-links", "", AbilityReadSensitive, false},
			{http.MethodGet, "/api/v1/server-links/{id}", "", AbilityReadSensitive, false},
			{http.MethodGet, "/api/v1/server-links/{id}/status", "", AbilityReadSensitive, false},
			{http.MethodGet, "/api/v1/server-links/{id}/pairing", "", AbilityRoot, false},
			{http.MethodPost, "/api/v1/server-links/invitations", `{}`, AbilityRoot, true},
			{http.MethodPost, "/api/v1/server-links/accept", `{}`, AbilityRoot, true},
			{http.MethodPost, "/api/v1/server-links/{id}/confirm", `{}`, AbilityRoot, true},
			{http.MethodPut, "/api/v1/server-links/{id}/grants", `{}`, AbilityRoot, true},
			{http.MethodPost, "/api/v1/server-links/{id}/suspend", `{}`, AbilityRoot, false},
			{http.MethodPost, "/api/v1/server-links/{id}/resume", `{}`, AbilityRoot, true},
			{http.MethodDelete, "/api/v1/server-links/{id}", "", AbilityRoot, false},
		},
		stepUp: func(t *testing.T, rt *Router, cookie *http.Cookie) {
			body := `{"password":"` + testAdminPassword + `","action":"manage","app":"` + serverLinksStepUpApp + `"}`
			if rec := serveMobile(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/auth/step-up", body)); rec.Code != http.StatusOK {
				t.Fatalf("step-up = %d %s", rec.Code, rec.Body.String())
			}
			installTestLinks(t, rt, &fakeLinkRole{})
		},
	}
}

func TestAuthzDeny_ServerLinks(t *testing.T) { runAuthzDeny(t, serverLinksDenyFeature()) }

const testInvitation = "invitation-secret-value"

type fakeLinkCore struct {
	coreapi.LinkCore
	role *fakeLinkRole
}

func (c fakeLinkCore) QueryStatus(context.Context, string) (coreapi.LinkStatus, error) {
	return c.role.peer, c.role.peerErr
}

func (fakeLinkCore) CreateInvitation(_ context.Context, r coreapi.LinkInviteRequest) (coreapi.LinkInvitation, error) {
	if r.Address == "198.51.100.7:7443" {
		return coreapi.LinkInvitation{}, &coreapi.LinkError{Code: coreapi.LinkCodeUnavailable}
	}
	return coreapi.LinkInvitation{Invitation: testInvitation}, nil
}
func (fakeLinkCore) ConfirmPairing(context.Context, string, string) (bool, error) { return true, nil }
func (fakeLinkCore) CloseLink(context.Context, string, string) error              { return nil }

type fakeLinkRole struct {
	enabled bool
	missing string
	peer    coreapi.LinkStatus
	peerErr error
}

func (r *fakeLinkRole) Core() (coreapi.LinkCore, error) { return fakeLinkCore{role: r}, nil }
func (r *fakeLinkRole) Health() (bool, string)          { return r.missing == "", r.missing }
func (r *fakeLinkRole) SetEnabled(on bool)              { r.enabled = on }
func (r *fakeLinkRole) SetNeeded(bool)                  {}
func (r *fakeLinkRole) SetBackend(link.Backend)         {}

func installTestLinks(t *testing.T, rt *Router, role *fakeLinkRole) (*link.Connector, *store.DB) {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "links.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveProject(ctx, store.Project{ID: "proj_a", Name: "a"}); err != nil {
		t.Fatal(err)
	}
	conn := &link.Connector{
		Service: &link.Service{DB: db, Sealer: secrets.NewManager(db, mk), Limits: link.LoadLimits(func(string) string { return "" })},
		Role:    role, Enabled: func(context.Context) (bool, error) { return true, nil },
	}
	conn.Attach()
	rt.SetServerLinks(conn)
	return conn, db
}

func TestServerLinksPairGrantLockRevoke(t *testing.T) {
	ctx := context.Background()
	rt, users := newTestRouter(t)
	cookie := loginTestSession(t, rt, users)
	role := &fakeLinkRole{missing: "the decision engine is off or not installed"}
	conn, db := installTestLinks(t, rt, role)

	call := func(method, path, body string, want int) string {
		t.Helper()
		rec := serveMobile(rt, authedRequest(t, cookie, method, "/api/v1/server-links"+path, body))
		if rec.Code != want {
			t.Fatalf("%s %s = %d %s, want %d", method, path, rec.Code, rec.Body.String(), want)
		}
		return rec.Body.String()
	}
	has := func(body string, parts ...string) {
		t.Helper()
		for _, p := range parts {
			if !strings.Contains(body, p) {
				t.Fatalf("%s misses %s", body, p)
			}
		}
	}
	proof := `"step_up":{"method":"password","password":"` + testAdminPassword + `"}`
	invite := `{"name":"nas","address":"nas.example.com:7443",` + proof + `}`

	has(call(http.MethodPost, "/invitations", `{"name":"nas","address":"nas.example.com:7443"}`, http.StatusForbidden), errCodeStepUpRequired)
	has(call(http.MethodPost, "/invitations", invite, http.StatusServiceUnavailable), errCodeLinkingUnavailable, "not installed")
	has(call(http.MethodGet, "", "", http.StatusOK), `"available":false`, "not installed", `"links":[]`)
	role.missing = ""
	call(http.MethodPost, "/invitations", strings.Replace(invite, "nas.example.com:7443", "0.0.0.0:7443", 1), http.StatusBadRequest)
	has(call(http.MethodPost, "/invitations", strings.Replace(invite, "nas.example.com:7443", "198.51.100.7:7443", 1), http.StatusConflict), "cannot listen on that address")

	var inv serverLinkInvitationResponse
	if err := json.Unmarshal([]byte(call(http.MethodPost, "/invitations", invite, http.StatusCreated)), &inv); err != nil || inv.Invitation != testInvitation {
		t.Fatalf("invitation = %+v, %v", inv, err)
	}
	id := "/" + inv.Link.ID
	has(call(http.MethodGet, id+"/pairing", "", http.StatusConflict), errCodeLinkNotReady)
	hash := strings.Repeat("a", 64)
	if err := conn.ReportEvent(ctx, inv.Link.ID, coreapi.LinkEvent{Kind: coreapi.LinkEventPairingReady, Pairing: &coreapi.LinkPairing{Phrase: "alpha bravo", PeerName: "peer", PeerKeyHash: hash}}); err != nil {
		t.Fatal(err)
	}
	has(call(http.MethodGet, id+"/pairing", "", http.StatusOK), "alpha bravo", hash)
	has(call(http.MethodPost, id+"/confirm", `{`+proof+`}`, http.StatusConflict), errCodeLinkPhrase)
	has(call(http.MethodPost, id+"/confirm", `{"phrase":"alpha delta",`+proof+`}`, http.StatusConflict), errCodeLinkPhrase)
	has(call(http.MethodPost, id+"/confirm", `{"phrase":" Alpha  bravo",`+proof+`}`, http.StatusOK), `"state":"active"`, `"grants":[]`)

	call(http.MethodPut, id+"/grants", `{`+proof+`}`, http.StatusBadRequest)
	status := `{"grants":[{"kind":"status","target":"proj_a"}],` + proof + `}`
	call(http.MethodPut, id+"/grants", strings.Replace(status, "proj_a", "proj_x", 1), http.StatusBadRequest)
	has(call(http.MethodPut, id+"/grants", status, http.StatusOK), "proj_a")
	if body := call(http.MethodGet, "", "", http.StatusOK); strings.Contains(body, testInvitation) || strings.Contains(body, "alpha bravo") {
		t.Fatalf("the list shows a pairing secret: %s", body)
	}

	if err := users.SetEmergencyLock(ctx, "root", "incident", time.Now()); err != nil {
		t.Fatal(err)
	}
	has(call(http.MethodPost, "/invitations", invite, http.StatusLocked), errCodeEmergencyLocked)
	has(call(http.MethodGet, "", "", http.StatusOK), `"available":false`, `"emergency_locked":true`)
	if _, err := users.ClearEmergencyLock(ctx, "root", time.Now()); err != nil {
		t.Fatal(err)
	}

	// The engine is gone: access can shrink and links can end, nothing else.
	role.missing = "gone"
	call(http.MethodPost, id+"/suspend", `{"reason":"incident"}`, http.StatusOK)
	has(call(http.MethodPost, id+"/resume", `{`+proof+`}`, http.StatusServiceUnavailable), errCodeLinkingUnavailable)
	has(call(http.MethodPut, id+"/grants", `{"grants":[],`+proof+`}`, http.StatusOK), `"grants":[]`)
	call(http.MethodPut, id+"/grants", status, http.StatusConflict)
	call(http.MethodDelete, id, "", http.StatusNoContent)
	has(call(http.MethodGet, id, "", http.StatusOK), `"state":"revoked"`)

	entries, err := db.ListAuditEntries(ctx, 100, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, e := range entries {
		seen[e.Action] = true
		if strings.Contains(e.Detail, testInvitation) || strings.Contains(e.Detail, "alpha bravo") {
			t.Fatalf("audit row holds a pairing secret: %s", e.Detail)
		}
	}
	for _, a := range []string{link.AuditInvited, link.AuditConfirmed, link.AuditGrants, link.AuditSuspended, link.AuditRevoked} {
		if !seen[a] {
			t.Errorf("no audit row for %s", a)
		}
	}
}

// A peer reads the apps of granted projects and nothing that names an address, a value or another project.
func TestServerLinkStatusShowsOnlyWhatWasGranted(t *testing.T) {
	ctx := context.Background()
	rt, users := newTestRouter(t)
	cookie := loginTestSession(t, rt, users)
	role := &fakeLinkRole{}
	conn, db := installTestLinks(t, rt, role)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.SaveProject(ctx, store.Project{ID: "proj_b", Name: "hidden-project"}))
	for app, project := range map[string]string{"photos": "proj_a", "payroll": "proj_b", "stray": ""} {
		must(db.SaveDesiredService(ctx, store.DesiredService{
			Name: app, Image: "registry.internal:5000/team/" + app + ":1.4", BindAddress: "10.0.0.9",
			Env: map[string]string{"DB_URL": "value-of-env"}, Domains: []string{app + ".lan.example"},
		}))
		if project != "" {
			must(db.UpdateServiceProject(ctx, app, project))
		}
		must(db.UpsertConditions(ctx, applicationControllerName(app), []reconcile.Condition{
			{Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionFalse, Reason: "ProbeFailed", Message: "dial 10.0.0.9:80"},
		}))
		must(db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "att-" + app, ServiceName: app, Image: "x", Status: store.DeployAttemptStatusFailed, StartedAt: time.Unix(1_700_000_000, 0), Error: "dial 10.0.0.9"}))
	}
	pair := func(key string, grants ...store.LinkGrant) string {
		l, _, err := conn.Service.Invite(ctx, link.Actor{Name: "root"}, "nas", "")
		must(err)
		must(conn.ReportEvent(ctx, l.ID, coreapi.LinkEvent{Kind: coreapi.LinkEventPairingReady, Pairing: &coreapi.LinkPairing{PeerKeyHash: strings.Repeat(key, 64)}}))
		_, err = conn.Service.Confirm(ctx, link.Actor{Name: "root"}, l.ID, grants)
		must(err)
		return l.ID
	}
	none := pair("a")
	st, err := conn.ReadStatus(ctx, none)
	must(err)
	if len(st.Apps)+len(st.Nodes) != 0 || st.ServerVersion != "" {
		t.Fatalf("a link without grants reads %+v", st)
	}
	id := pair("b", store.LinkGrant{Kind: store.LinkGrantStatus, Target: "proj_a"})
	st, err = conn.ReadStatus(ctx, id)
	must(err)
	want := coreapi.LinkAppStatus{Project: "a", Name: "photos", Health: "down", Version: "1.4", LastDeployAtUnix: 1_700_000_000, LastDeployResult: "failed"}
	if len(st.Apps) != 1 || st.Apps[0] != want || len(st.Nodes) != 0 {
		t.Fatalf("status = %+v, want only %+v", st, want)
	}
	must(conn.Service.SetGrants(ctx, link.Actor{Name: "root"}, id, nil))
	if st, err = conn.ReadStatus(ctx, id); err != nil || len(st.Apps) != 0 {
		t.Fatalf("after the grant was removed: %+v, %v", st, err)
	}

	// The other direction: what this server shows of the peer.
	get := func(path string, want int) string {
		t.Helper()
		rec := serveMobile(rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/server-links/"+id+path, ""))
		if rec.Code != want {
			t.Fatalf("GET %s = %d %s, want %d", path, rec.Code, rec.Body.String(), want)
		}
		return rec.Body.String()
	}
	must(conn.ReportEvent(ctx, id, coreapi.LinkEvent{Kind: coreapi.LinkEventConnected}))
	if body := get("", http.StatusOK); !strings.Contains(body, `"connection":{"connected":true`) || !strings.Contains(body, `"last_seen_at"`) {
		t.Fatalf("connection is not shown: %s", body)
	}
	role.peer = coreapi.LinkStatus{ServerVersion: "2.0.0", ObservedAtUnix: 1 << 60, Apps: []coreapi.LinkAppStatus{{Project: "p", Name: "x\u202ey", Health: "healthy", LastDeployAtUnix: 5}}}
	if body := get("/status", http.StatusOK); !strings.Contains(body, `"health":"healthy"`) || strings.Contains(body, "\u202e") || strings.Contains(body, "observed_at") {
		t.Fatalf("peer status = %s", body)
	}
	role.peerErr = &coreapi.LinkError{Code: coreapi.LinkCodeUnavailable, Message: "private text"}
	if body := get("/status", http.StatusServiceUnavailable); !strings.Contains(body, errCodeLinkPeerOffline) || strings.Contains(body, "private text") {
		t.Fatalf("offline peer = %s", body)
	}
	role.peerErr = &coreapi.LinkError{Code: coreapi.LinkCodeRefused}
	get("/status", http.StatusConflict)
	must(conn.Service.Suspend(ctx, link.Actor{Name: "root"}, id, "pause"))
	get("/status", http.StatusConflict)
}

func TestServerLinkChangeByTokenAuditsTheToken(t *testing.T) {
	ctx := context.Background()
	rt, users := newTestRouter(t)
	loginTestSession(t, rt, users)
	_, db := installTestLinks(t, rt, &fakeLinkRole{})
	list, err := users.ListUsers(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("users = %d, %v", len(list), err)
	}
	owner := list[0].ID
	if err := users.SaveAPIToken(ctx, store.APIToken{ID: "tok-link", Name: "ci", TokenHash: hashToken("link-fake"), Abilities: []string{AbilityRoot}, OwnerUserID: owner}); err != nil {
		t.Fatal(err)
	}
	body := `{"name":"nas","address":"nas.example.com:7443","step_up":{"method":"password","password":"` + testAdminPassword + `"}}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/server-links/invitations", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer link-fake")
	if rec := serveMobile(rt, req); rec.Code != http.StatusCreated {
		t.Fatalf("invite = %d %s", rec.Code, rec.Body.String())
	}
	entries, err := db.ListAuditEntries(ctx, 10, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Action == link.AuditInvited && e.ActorType == "token" && e.ActorID == "tok-link" && strings.Contains(e.Detail, `"owner_id":"`+owner+`"`) {
			return
		}
	}
	t.Fatalf("no invite row for the token: %+v", entries)
}
