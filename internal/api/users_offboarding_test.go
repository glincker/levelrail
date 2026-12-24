package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/mail"
	"github.com/glincker/levelrail/internal/store"
)

type offboardFixture struct {
	t      *testing.T
	rt     *Router
	db     *store.DB
	admin  *http.Cookie
	person store.User
	cookie *http.Cookie
	bearer createTokenResponse
}

func newOffboardFixture(t *testing.T) *offboardFixture {
	t.Helper()
	rt, db := newTestRouter(t)
	f := &offboardFixture{t: t, rt: rt, db: db, admin: loginTestSession(t, rt, db)}
	person, err := rt.createLocalUser(context.Background(), "leaver@example.com", "Pat", "correct horse battery", []string{AbilityRead, AbilityWrite})
	if err != nil {
		t.Fatal(err)
	}
	f.person = person
	f.cookie = sessionCookieForTest(t, rt, f.person.ID)
	f.bearer = mintTokenAs(t, rt, f.cookie, "ci")
	return f
}

func (f *offboardFixture) path() string { return "/api/v1/users/" + f.person.ID + "/offboarding" }

func (f *offboardFixture) do(cookie *http.Cookie, method, path, body string) *httptest.ResponseRecorder {
	f.t.Helper()
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, authedRequest(f.t, cookie, method, path, body))
	return rec
}

func (f *offboardFixture) plan() offboardingPlan {
	f.t.Helper()
	rec := f.do(f.admin, http.MethodGet, f.path(), "")
	var p offboardingPlan
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || rec.Code != http.StatusOK {
		f.t.Fatalf("plan: %d %v %s", rec.Code, err, rec.Body)
	}
	return p
}

func (f *offboardFixture) run(hash string, keep bool) (offboardUserResult, *httptest.ResponseRecorder) {
	f.t.Helper()
	body, err := json.Marshal(offboardUserRequest{PlanHash: hash, KeepUser: keep})
	if err != nil {
		f.t.Fatal(err)
	}
	rec := f.do(f.admin, http.MethodPost, f.path(), string(body))
	var res offboardUserResult
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	return res, rec
}

// canSignIn tries a fresh password sign-in.
func (f *offboardFixture) canSignIn() bool {
	f.t.Helper()
	return lifecycleLogin(f.rt, f.person.Email).Code == http.StatusOK
}

func (f *offboardFixture) statuses(res offboardUserResult) map[string]string {
	out := map[string]string{}
	for _, s := range res.Steps {
		out[s.Step] = s.Status
	}
	return out
}

// personCanGetIn reports whether the person's old session and old token are still accepted.
func (f *offboardFixture) personCanGetIn() (session, bearer bool) {
	f.t.Helper()
	session = f.do(f.cookie, http.MethodGet, "/api/v1/auth/session", "").Code == http.StatusOK
	req := httptest.NewRequest(http.MethodGet, "/api/v1/apps", nil)
	req.Header.Set("Authorization", "Bearer "+f.bearer.Token)
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, req)
	return session, rec.Code == http.StatusOK
}

func (f *offboardFixture) exec(query string, args ...any) {
	f.t.Helper()
	if _, err := f.db.ExecContext(context.Background(), query, args...); err != nil {
		f.t.Fatal(err)
	}
}

func (f *offboardFixture) blockerCodes() []string {
	f.t.Helper()
	var out []string
	for _, b := range f.plan().Blockers {
		out = append(out, b.Code)
	}
	return out
}

func TestUserOffboarding_PlanAndRemove(t *testing.T) {
	f := newOffboardFixture(t)
	now := time.Now()
	f.exec(`INSERT INTO pipelines (id, app_name, name, yaml, created_at, updated_at, grant_type, grant_id) VALUES
		('pl_token', 'web', 'release', '', '', '', 'token', ?), ('pl_old', 'web', 'legacy', '', '', '', '', ''), ('pl_other', 'web', 'other', '', '', '', 'user', 'user_other')`, f.bearer.ID)
	f.exec(`INSERT INTO account_ssh_keys (id, name, public_key, key_type, fingerprint, created_at, created_by) VALUES ('key_1', 'laptop', 'k', 'ed25519', 'fp', '', ?)`, f.person.ID)
	if err := f.db.SaveInvite(context.Background(), store.Invite{ID: "inv_1", Email: "new@example.com", Abilities: []string{AbilityRead}, TokenHash: "h1", CreatedBy: f.person.ID, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}

	raw := f.do(f.admin, http.MethodGet, f.path(), "").Body.String()
	if strings.Contains(raw, f.bearer.Token) || strings.Contains(raw, f.cookie.Value) {
		t.Fatal("the plan carries a credential")
	}
	p := f.plan()
	if len(p.Tokens) != 1 || p.Tokens[0].Name != "ci" || len(p.Sessions) == 0 || len(p.Memberships) == 0 || len(p.Invites) != 1 || !p.CanRemove {
		t.Fatalf("plan = %+v", p)
	}
	if len(p.Stops) != 1 || p.Stops[0].ID != "pl_token" || p.Stops[0].ViaToken != f.bearer.ID {
		t.Fatalf("stops = %+v", p.Stops)
	}
	if len(p.Stays) != 1 || p.Stays[0].ID != "key_1" {
		t.Fatalf("stays = %+v", p.Stays)
	}
	if !slices.Contains(p.NotTracked, "node_join_tokens") {
		t.Fatalf("server join commands are not mentioned: %v", p.NotTracked)
	}
	if s, b := f.personCanGetIn(); !s || !b || !f.canSignIn() {
		t.Fatalf("positive control: session %v, bearer %v", s, b)
	}

	res, rec := f.run(p.PlanHash, false)
	if rec.Code != http.StatusOK || res.Outcome != offboardRemoved || len(res.Steps) != 7 || res.Steps[0].Step != offboardStepSignIn {
		t.Fatalf("run: %d %s", rec.Code, rec.Body)
	}
	if res.Steps[1].Count != 1 || res.Steps[2].Count == 0 {
		t.Fatalf("closed tokens and sessions are not counted: %+v", res.Steps)
	}
	if s, b := f.personCanGetIn(); s || b {
		t.Fatalf("access after removal: session %v, bearer %v", s, b)
	}
	if inv, err := f.db.GetInviteByID(context.Background(), "inv_1"); err != nil || inv.RevokedAt == nil {
		t.Fatalf("invite still open: %+v %v", inv, err)
	}
	var audited int
	if err := f.db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM audit_log WHERE action LIKE 'user.offboard.%'`).Scan(&audited); err != nil || audited != 7 {
		t.Fatalf("audit rows = %d %v", audited, err)
	}
	if _, rec := f.run(p.PlanHash, false); rec.Code != http.StatusNotFound {
		t.Fatalf("repeat: %d %s", rec.Code, rec.Body)
	}
}

func TestUserOffboarding_KeepUserIsRepeatable(t *testing.T) {
	f := newOffboardFixture(t)
	res, rec := f.run(f.plan().PlanHash, true)
	if rec.Code != http.StatusOK || res.Outcome != offboardDisabled {
		t.Fatalf("run: %d %s", rec.Code, rec.Body)
	}
	if s, b := f.personCanGetIn(); s || b || f.canSignIn() {
		t.Fatalf("access after disabling: session %v, bearer %v", s, b)
	}
	p := f.plan()
	if !p.User.Disabled || len(p.Tokens)+len(p.Sessions)+len(p.Memberships) != 0 {
		t.Fatalf("plan after = %+v", p)
	}
	res, _ = f.run(p.PlanHash, true)
	for _, s := range res.Steps {
		if s.Status != offboardNothing {
			t.Errorf("repeat step %+v", s)
		}
	}
}

func TestUserOffboarding_Refusals(t *testing.T) {
	f := newOffboardFixture(t)
	other := storeUserWithAbilitiesForTest(t, f.db, "other@example.com", []string{AbilityRead, AbilityWrite})
	for name, cookie := range map[string]*http.Cookie{"the person": f.cookie, "a member": sessionCookieForTest(t, f.rt, other.ID)} {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			if rec := f.do(cookie, method, f.path(), ""); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s = %d", name, method, rec.Code)
			}
		}
	}
	if rec := f.do(f.admin, http.MethodGet, "/api/v1/users/user_missing/offboarding", ""); rec.Code != http.StatusNotFound {
		t.Errorf("missing user = %d", rec.Code)
	}
	if _, rec := f.run("", false); rec.Code != http.StatusBadRequest {
		t.Errorf("no plan hash = %d", rec.Code)
	}
	stale := f.plan().PlanHash
	if rec := f.do(f.admin, http.MethodPut, "/api/v1/users/"+f.person.ID+"/abilities", `{"abilities":["read"]}`); rec.Code != http.StatusOK {
		t.Fatalf("change abilities: %d %s", rec.Code, rec.Body)
	}
	if _, rec := f.run(stale, false); rec.Code != http.StatusConflict || errorCode(t, rec) != "plan_changed" {
		t.Errorf("changed plan = %d %s", rec.Code, rec.Body)
	}
	if s, b := f.personCanGetIn(); !s || !b {
		t.Errorf("a refused run took access away: session %v, bearer %v", s, b)
	}
}

func TestUserOffboarding_Blockers(t *testing.T) {
	f := newOffboardFixture(t)
	ctx := context.Background()
	if err := f.db.SaveOrganization(ctx, store.Organization{ID: "org_x", Name: "Team X", CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	for id, role := range map[string]string{f.person.ID: store.TeamRoleOwner, storeUserForTest(t, f.db, "mate@example.com").ID: store.TeamRoleViewer} {
		if err := f.db.AddTeamMember(ctx, "org_x", id, role); err != nil {
			t.Fatal(err)
		}
	}
	if got := f.blockerCodes(); !slices.Equal(got, []string{deleteBlockTeamOwner}) {
		t.Fatalf("sole team owner: %v", got)
	}
	for _, keep := range []bool{false, true} {
		if _, rec := f.run(f.plan().PlanHash, keep); rec.Code != http.StatusConflict || errorCode(t, rec) != "offboarding_blocked" {
			t.Fatalf("blocked run keep=%v: %d %s", keep, rec.Code, rec.Body)
		}
	}
	if _, b := f.personCanGetIn(); !b {
		t.Fatal("a blocked run revoked the token")
	}

	admin, err := f.db.GetUserByEmail(ctx, testAdminUsername)
	if err != nil {
		t.Fatal(err)
	}
	f.person = *admin
	if got := f.blockerCodes(); !slices.Contains(got, offboardBlockOwnAccount) || !slices.Contains(got, deleteBlockLastRoot) {
		t.Fatalf("own account, last root: %v", got)
	}
	second := storeUserWithAbilitiesForTest(t, f.db, "root2@example.com", []string{AbilityRoot})
	if got := f.blockerCodes(); slices.Contains(got, deleteBlockLastRoot) {
		t.Fatalf("a second root still blocks: %v", got)
	}
	if err := f.rt.authEngine.DisableUser(ctx, second.ID); err != nil {
		t.Fatal(err)
	}
	if got := f.blockerCodes(); !slices.Contains(got, deleteBlockLastRoot) {
		t.Fatalf("a disabled root counts as cover: %v", got)
	}
}

func TestUserOffboarding_DirectoryManagedMayOnlyBeDisabled(t *testing.T) {
	h := newSCIMHarness(t)
	f := &offboardFixture{t: t, rt: h.rt, db: h.db, admin: h.admin, person: h.platformUser(h.createUser("dir@example.com"))}
	p := f.plan()
	if p.CanRemove || !p.CanDisable || len(p.Blockers) != 1 || p.Blockers[0].Code != offboardBlockSCIM {
		t.Fatalf("plan = %+v", p)
	}
	if _, rec := f.run(p.PlanHash, false); rec.Code != http.StatusConflict {
		t.Fatalf("remove: %d", rec.Code)
	}
	if res, rec := f.run(p.PlanHash, true); res.Outcome != offboardDisabled {
		t.Fatalf("disable: %d %s", rec.Code, rec.Body)
	}
	if rec := f.enable(); rec.Code != http.StatusConflict || errorCode(t, rec) != offboardBlockSCIM {
		t.Fatalf("enable: %d %s", rec.Code, rec.Body)
	}
	// Switched off by the directory itself, which also drops the membership.
	f.person = h.platformUser(h.createUser("off@example.com"))
	engine, err := h.rt.libSessions.EngineIDFor(context.Background(), f.person.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rec := h.patch("/Users/"+engine, `[{"op":"replace","path":"active","value":false}]`); rec.Code != http.StatusOK {
		t.Fatalf("deactivate: %d %s", rec.Code, rec.Body)
	}
	if rec := f.enable(); rec.Code != http.StatusConflict || !h.rt.accountDisabled(context.Background(), f.person.ID) {
		t.Fatalf("enable after the directory switched it off: %d %s", rec.Code, rec.Body)
	}
}

func TestUserOffboarding_FailureInTheMiddleOnlyShrinksAccess(t *testing.T) {
	f := newOffboardFixture(t)
	f.exec(`CREATE TRIGGER offboard_block BEFORE DELETE ON team_members BEGIN SELECT RAISE(ABORT, 'blocked'); END`)
	first := f.plan().PlanHash
	res, rec := f.run(first, false)
	if rec.Code != http.StatusOK || res.Outcome != offboardIncomplete || f.statuses(res)[offboardStepMemberships] != offboardFailed || f.statuses(res)[offboardStepAccount] != offboardNotRun {
		t.Fatalf("run: %d %s", rec.Code, rec.Body)
	}
	if s, b := f.personCanGetIn(); s || b || f.canSignIn() {
		t.Fatalf("access after a partial run: session %v, bearer %v", s, b)
	}
	if u, err := f.db.GetUserByID(context.Background(), f.person.ID); err != nil || !slices.Equal(u.Abilities, f.person.Abilities) {
		t.Fatalf("user after a partial run: %+v %v", u, err)
	}
	if _, rec := f.run(first, false); errorCode(t, rec) != "plan_changed" {
		t.Fatalf("old plan accepted: %d %s", rec.Code, rec.Body)
	}
	f.exec(`DROP TRIGGER offboard_block`)
	if res, rec := f.run(f.plan().PlanHash, false); res.Outcome != offboardRemoved {
		t.Fatalf("second run: %d %s", rec.Code, rec.Body)
	}
}

// Leaving the instance team recomputes abilities from the teams left, which must never add one.
func TestUserOffboarding_LeavingATeamNeverAddsAbilities(t *testing.T) {
	f := newOffboardFixture(t)
	ctx := context.Background()
	limited := storeUserWithAbilitiesForTest(t, f.db, "limited@example.com", []string{AbilityRead})
	if err := f.db.SaveOrganization(ctx, store.Organization{ID: "org_y", Name: "Team Y", CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.AddTeamMember(ctx, "org_y", limited.ID, store.TeamRoleAdmin); err != nil {
		t.Fatal(err)
	}
	if err := f.db.UpdateUserAbilities(ctx, limited.ID, []string{AbilityRead}); err != nil {
		t.Fatal(err)
	}
	req := authedRequest(t, f.admin, http.MethodPost, "/", "")
	if _, err := f.rt.offboardLeaveTeams(req, limited.ID, []offboardingMembership{{TeamID: store.DefaultTeamID}}); err != nil {
		t.Fatal(err)
	}
	u, err := f.db.GetUserByID(ctx, limited.ID)
	if err != nil || slices.ContainsFunc(u.Abilities, func(a string) bool { return a != AbilityRead }) {
		t.Fatalf("abilities grew: %+v %v", u, err)
	}
}

func (f *offboardFixture) enable() *httptest.ResponseRecorder {
	f.t.Helper()
	return f.do(f.admin, http.MethodPost, "/api/v1/users/"+f.person.ID+"/enable", "")
}

// A person who keeps creating tokens, invites or names must not be able to stop the run.
func TestUserOffboarding_ThePersonCannotStallTheRun(t *testing.T) {
	f := newOffboardFixture(t)
	reviewed := f.plan().PlanHash
	late := mintTokenAs(t, f.rt, f.cookie, "late")
	sessionCookieForTest(t, f.rt, f.person.ID)
	f.exec(`UPDATE users SET display_name = 'Someone Else' WHERE id = ?`, f.person.ID)
	now := time.Now()
	if err := f.db.SaveInvite(context.Background(), store.Invite{ID: "inv_late", Email: "late@example.com", Abilities: []string{AbilityRead}, TokenHash: "h2", CreatedBy: f.person.ID, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	res, rec := f.run(reviewed, true)
	if rec.Code != http.StatusOK || res.Outcome != offboardDisabled {
		t.Fatalf("run: %d %s", rec.Code, rec.Body)
	}
	if rec := rootTokenRequest(f.rt, late.Token, http.MethodGet, "/api/v1/apps", "", t); rec.Code == http.StatusOK {
		t.Fatal("the token made after the review still works")
	}
	if inv, err := f.db.GetInviteByID(context.Background(), "inv_late"); err != nil || inv.RevokedAt == nil {
		t.Fatalf("the invite made after the review is open: %+v %v", inv, err)
	}
}

func TestUserEnable_LiftsOnlyTheFlag(t *testing.T) {
	f := newOffboardFixture(t)
	if res, rec := f.run(f.plan().PlanHash, true); res.Outcome != offboardDisabled {
		t.Fatalf("disable: %d %s", rec.Code, rec.Body)
	}
	member := storeUserWithAbilitiesForTest(t, f.db, "member@example.com", []string{AbilityRead, AbilityWrite})
	if rec := f.do(sessionCookieForTest(t, f.rt, member.ID), http.MethodPost, "/api/v1/users/"+f.person.ID+"/enable", ""); rec.Code != http.StatusForbidden || f.canSignIn() {
		t.Fatalf("a member enabled the account: %d", rec.Code)
	}
	if rec := f.enable(); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"disabled":true`) {
		t.Fatalf("enable: %d %s", rec.Code, rec.Body)
	}
	if s, b := f.personCanGetIn(); s || b {
		t.Fatalf("enabling brought old access back: session %v, bearer %v", s, b)
	}
	if !f.canSignIn() {
		t.Fatal("the person cannot sign in again")
	}
	if p := f.plan(); len(p.Tokens)+len(p.Memberships) != 0 {
		t.Fatalf("enabling restored tokens or teams: %+v", p)
	}
	var audited int
	if err := f.db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM audit_log WHERE action = ?`, auditActionUserEnabled).Scan(&audited); err != nil || audited != 1 {
		t.Fatalf("audit rows = %d %v", audited, err)
	}
	f.person.ID = "user_missing"
	if rec := f.enable(); rec.Code != http.StatusNotFound {
		t.Fatalf("missing user: %d", rec.Code)
	}
}

func TestUserEnable_SingleSignOnDecides(t *testing.T) {
	f := newOffboardFixture(t)
	ctx := context.Background()
	if err := f.db.SaveOAuthIdentity(ctx, store.OAuthIdentity{ID: "oid_1", UserID: f.person.ID, Provider: store.OAuthProviderGoogle, ProviderUserID: "ext-1", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.UpdateOAuthProviderSettings(ctx, store.OAuthProviderSettings{Provider: store.OAuthProviderGoogle, Enabled: true, ClientID: "client"}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.SetOAuthSSOPolicy(ctx, store.OAuthProviderGoogle, store.OAuthSSOPolicy{JITProvisioning: true}); err != nil {
		t.Fatal(err)
	}
	if err := f.rt.authEngine.DisableUser(ctx, f.person.ID); err != nil {
		t.Fatal(err)
	}
	if rec := f.enable(); rec.Code != http.StatusConflict || errorCode(t, rec) != offboardBlockSSO || f.canSignIn() {
		t.Fatalf("enable: %d %s", rec.Code, rec.Body)
	}
}

func TestUserOffboarding_MailboxesAreListedAndPendingOnesReported(t *testing.T) {
	f := newOffboardFixture(t)
	ctx := context.Background()
	f.rt.mail.boxes = f.db
	if err := f.db.ClaimMailDomain(ctx, store.MailDomain{Domain: "example.test", Service: "mail-mox", TeamID: store.DefaultTeamID}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"up", "down"} {
		if err := f.db.CreateMailbox(ctx, store.Mailbox{Address: name + "@example.test", Domain: "example.test", Localpart: name, Service: name, TeamID: store.DefaultTeamID, LinkedUserID: f.person.ID}); err != nil {
			t.Fatal(err)
		}
	}
	eng := &fakeMailEngine{disabled: map[string]string{}}
	f.rt.mail.engine = func(_ context.Context, service string) (mail.Engine, error) {
		if !accountMutationMu.TryLock() {
			t.Error("the mail server is called while the account lock is held")
		} else {
			accountMutationMu.Unlock()
		}
		if service == "down" {
			return nil, errMailEngineMissing
		}
		return eng, nil
	}
	p := f.plan()
	if len(p.Mailboxes) != 2 {
		t.Fatalf("plan mailboxes = %+v", p.Mailboxes)
	}
	res, rec := f.run(p.PlanHash, true)
	last := res.Steps[len(res.Steps)-1]
	if last.Step != offboardStepMailboxes || last.Status != offboardPending || last.Count != 1 || !slices.Equal(res.PendingMailboxes, []string{"down@example.test"}) {
		t.Fatalf("run: %d %s", rec.Code, rec.Body)
	}
	if eng.disabled["up@example.test"] == "" {
		t.Fatal("the reachable mailbox still accepts sign-in")
	}
	// The person left the team by now, the mailbox that is owed must still be seen.
	if p := f.plan(); len(p.Mailboxes) != 1 || p.Mailboxes[0].Address != "down@example.test" {
		t.Fatalf("plan after = %+v", p.Mailboxes)
	}
}

func TestLastUsableRootIsKept(t *testing.T) {
	enableAccessRoles(t)
	rt, db := newTestRouter(t)
	ctx := context.Background()
	cookie := loginTestSession(t, rt, db)
	role := createCustomRole(t, rt, cookie, `{"name":"owners","abilities":["root"]}`)
	admin, err := db.GetUserByEmail(ctx, testAdminUsername)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetUserRole(ctx, admin.ID, role.ID); err != nil {
		t.Fatal(err)
	}
	off := storeUserWithAbilitiesForTest(t, db, "off@example.com", []string{AbilityRoot})
	if err := rt.authEngine.DisableUser(ctx, off.ID); err != nil {
		t.Fatal(err)
	}
	if rec := roleReq(t, rt, cookie, http.MethodPut, "/api/v1/roles/"+role.ID, `{"name":"owners","abilities":["read"]}`); rec.Code != http.StatusConflict {
		t.Fatalf("a disabled root covers a role edit: %d %s", rec.Code, rec.Body)
	}
	plain := seedMatrixToken(t, db, "tok_usable_root", []string{AbilityRoot})
	if rec := rootTokenRequest(rt, plain, http.MethodPut, "/api/v1/users/"+admin.ID+"/abilities", `{"abilities":["read"]}`, t); rec.Code != http.StatusConflict {
		t.Fatalf("root taken from the last usable root: %d %s", rec.Code, rec.Body)
	}
	req := authedRequest(t, cookie, http.MethodPost, "/", "")
	if _, err := rt.offboardAccount(req, admin.ID); !errors.Is(err, errLastRoot) {
		t.Fatalf("the last usable root was removed: %v", err)
	}
}
