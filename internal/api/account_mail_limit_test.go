package api

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// giveAdminEmail replaces the bootstrap admin's bare username with a mailable address.
func giveAdminEmail(t *testing.T, db *store.DB) {
	t.Helper()
	user, err := db.GetUserByEmail(context.Background(), testAdminUsername)
	if err != nil {
		t.Fatalf("get admin: %v", err)
	}
	if err := db.UpdateUserEmail(context.Background(), user.ID, "admin@example.com"); err != nil {
		t.Fatalf("set admin email: %v", err)
	}
}

func waitForMailCount(t *testing.T, m *addressedMail, to string, want int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && m.count(to) < want {
		time.Sleep(5 * time.Millisecond)
	}
	// A moment more, so an extra send would show.
	time.Sleep(50 * time.Millisecond)
	if got := m.count(to); got != want {
		t.Fatalf("mails = %d, want %d", got, want)
	}
}

func TestAccountChangeMail_HourlyLimitThenOneSummary(t *testing.T) {
	h := newCodeHarness(t, false)
	mail := &addressedMail{}
	h.rt.emailSender = mail
	for range 10 {
		h.rt.mailAccountChange(context.Background(), h.user.ID, accountEventTokenCreated)
	}
	waitForMailCount(t, mail, codeTestEmail, 4)
	summaries := 0
	for _, s := range mail.sent {
		if strings.Contains(s.body, "paused") {
			summaries++
		}
	}
	if summaries != 1 {
		t.Fatalf("summaries = %d, want 1", summaries)
	}
	// Another kind of change has its own window.
	h.rt.mailAccountChange(context.Background(), h.user.ID, accountEventPasswordChanged)
	waitForMailCount(t, mail, codeTestEmail, 5)
}

func TestAccountChangeMail_DeviceSignIn(t *testing.T) {
	rt, db := newTestRouter(t)
	mail := &addressedMail{}
	rt.emailSender = mail
	cookie := loginTestSession(t, rt, db)
	giveAdminEmail(t, db)
	started := startDeviceAuth(t, rt, "laptop")
	rec := serveMobile(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/auth/device/"+started.UserCode+"/approve", ""))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("approve = %d %s", rec.Code, rec.Body)
	}
	if rec := pollDeviceToken(t, rt, started.DeviceCode); rec.Code != http.StatusOK {
		t.Fatalf("poll = %d %s", rec.Code, rec.Body)
	}
	assertTokenMail(t, mail)
}

func TestAccountChangeMail_MobilePairing(t *testing.T) {
	rt, db := newTestRouter(t)
	mail := &addressedMail{}
	rt.emailSender = mail
	cookie := loginTestSession(t, rt, db)
	giveAdminEmail(t, db)
	pairDevice(t, rt, cookie)
	assertTokenMail(t, mail)
}

func TestAccountChangeMail_MCPGrantNotRefresh(t *testing.T) {
	o := newMCPOAuthHarness(t)
	mail := &addressedMail{}
	o.rt.emailSender = mail
	giveAdminEmail(t, o.db)
	issued := o.issue()
	assertTokenMail(t, mail)
	before := mail.total()
	decodeTokens(t, o.token(url.Values{"grant_type": {"refresh_token"}, "client_id": {o.client}, "refresh_token": {issued.RefreshToken}}))
	time.Sleep(50 * time.Millisecond)
	if mail.total() != before {
		t.Fatal("a refresh must not send a new-token mail")
	}
}

func assertTokenMail(t *testing.T, m *addressedMail) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if m.has("A new API token was created") {
			return
		}
	}
	t.Fatal("no new-token mail")
}

func (m *addressedMail) total() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sent)
}

func (m *addressedMail) has(text string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.sent {
		if strings.Contains(s.body, text) {
			return true
		}
	}
	return false
}

func TestAccountChangeMail_TokenRotate(t *testing.T) {
	rt, db := newTestRouter(t)
	rt.gitConnSecrets = newFakeGitConnSecrets()
	rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "", false })
	cookie := loginTestSession(t, rt, db)
	old := mintTokenAs(t, rt, cookie, "ci")
	giveAdminEmail(t, db)
	mail := &addressedMail{}
	rt.emailSender = mail
	if rec := rotateAs(t, rt, cookie, old.ID); rec.Code != http.StatusCreated {
		t.Fatalf("rotate = %d %s", rec.Code, rec.Body)
	}
	assertTokenMail(t, mail)
}

func TestAccountChangeMail_AgentToken(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	giveAdminEmail(t, db)
	mail := &addressedMail{}
	rt.emailSender = mail
	rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/agents", `{"name":"coder","client_kind":"claude-code","abilities":["read"]}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create agent = %d %s", rec.Code, rec.Body)
	}
	assertTokenMail(t, mail)
}

func TestAccountChangeMail_CLIPairing(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	giveAdminEmail(t, db)
	mail := &addressedMail{}
	rt.emailSender = mail
	p := newCLIPairing(t, rt, cookie)
	if rec := serveMobile(rt, cliRedeemRequest(p.Code, "10.0.9.1")); rec.Code != http.StatusCreated {
		t.Fatalf("redeem = %d %s", rec.Code, rec.Body)
	}
	assertTokenMail(t, mail)
}

func TestAccountChangeMail_SiteDeployToken(t *testing.T) {
	rt, db, cookie := hookTestSite(t, false)
	giveAdminEmail(t, db)
	mail := &addressedMail{}
	rt.emailSender = mail
	refused := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/static-sites/docs/deploy-tokens", `{"name":"gha","expires_in_days":-1}`)
	if refused.Code != http.StatusBadRequest {
		t.Fatalf("refused mint = %d %s", refused.Code, refused.Body)
	}
	mintSiteDeployToken(t, rt, cookie)
	waitForMailCount(t, mail, "admin@example.com", 1)
}
