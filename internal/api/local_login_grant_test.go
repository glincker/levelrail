package api

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/authengine"
	"github.com/glincker/levelrail/internal/desktopmode"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/vmruntime"
)

type localLoginServer struct {
	base  string
	login func(t *testing.T) (apiclient.LocalLogin, apiclient.Credentials, *http.Cookie)
}

// newLocalLoginServer runs the real router behind the real desktop mode guard on a random loopback port.
func newLocalLoginServer(t *testing.T) (localLoginServer, *store.DB, *scriptedRuntime) {
	t.Helper()
	rt, db, fake := newAccessTestRouter(t)
	loginTestSession(t, rt, db)
	srv := httptest.NewUnstartedServer(nil)
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	dir := t.TempDir()
	tokens, err := desktopmode.NewTokens(dir)
	if err != nil {
		t.Fatal(err)
	}
	svc := desktopmode.New(desktopmode.Config{
		Tokens: tokens, Sessions: rt.LibSessions(), Ports: []string{port},
		TTL: func(context.Context) time.Duration { return time.Hour },
		Admin: func(ctx context.Context) (authengine.LegacyUser, error) {
			users, err := db.ListUsers(ctx)
			if err != nil {
				return authengine.LegacyUser{}, err
			}
			return toLibUser(users[0]), nil
		},
		FailuresPerMin: 10, Block: time.Second, Logger: discardLogger(),
	})
	srv.Config.Handler = svc.Wrap(rt.Handler())
	srv.Start()
	t.Cleanup(srv.Close)
	// The listener is this test process, not the VM's ssh forward.
	t.Cleanup(apiclient.SetLocalForwardCheck(func(context.Context, string) error { return nil }))
	s := localLoginServer{base: "http://levelrail.localhost:" + port}
	previous := ""
	s.login = func(t *testing.T) (apiclient.LocalLogin, apiclient.Credentials, *http.Cookie) {
		t.Helper()
		raw, err := os.ReadFile(desktopmode.TokenPath(dir))
		if err != nil {
			t.Fatal(err)
		}
		p, _ := net.LookupPort("tcp", port)
		cookie, _, err := vmruntime.Exchange(context.Background(), &http.Client{}, p, strings.TrimSpace(string(raw)))
		if err != nil {
			t.Fatalf("exchange: %v", err)
		}
		var saved apiclient.Credentials
		got, err := apiclient.IssueLocalLogin(context.Background(), apiclient.LocalLoginRequest{
			BaseURL: s.base, Session: cookie, Days: 1, UserAgent: "test",
			Save: func(c apiclient.Credentials) error { saved = c; return nil }, PreviousTokenID: previous,
		})
		if err != nil {
			t.Fatalf("IssueLocalLogin: %v", err)
		}
		previous = saved.TokenID
		if len(got.Warnings) != 0 {
			t.Fatalf("warnings: %v", got.Warnings)
		}
		return got, saved, cookie
	}
	return s, db, fake
}

func localStatus(t *testing.T, base, method, path, body, token string, cookie *http.Cookie) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), method, base+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	resp, err := (&http.Client{Transport: apiclient.LocalPinTransport()}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b := make([]byte, 600)
	n, _ := resp.Body.Read(b)
	return resp.StatusCode, string(b[:n])
}

func TestLocalLoginTokenAbilitiesThroughRealHandlers(t *testing.T) {
	s, db, fake := newLocalLoginServer(t)
	got, creds, cookie := s.login(t)
	if got.ExpiresAt == "" || creds.APIURL != s.base || creds.Token == "" {
		t.Fatalf("login = %+v url = %q", got, creds.APIURL)
	}
	exp, err := time.Parse(time.RFC3339, got.ExpiresAt)
	if err != nil || time.Until(exp) > 24*time.Hour || time.Until(exp) < 23*time.Hour {
		t.Fatalf("expires_at = %q", got.ExpiresAt)
	}
	if code, _ := localStatus(t, s.base, http.MethodGet, "/api/v1/iam/policies", "", "", cookie); code != http.StatusUnauthorized {
		t.Errorf("the exchanged session still works: %d", code)
	}
	ctx := context.Background()
	c := apiclient.NewClient(s.base, creds.Token)
	if _, err := c.CreateDatabase(ctx, apiclient.DatabaseResource{Name: "fresh", Engine: "postgres", Version: "16"}); err != nil {
		t.Fatalf("create database: %v", err)
	}
	fake.outs = []string{"", ""}
	if _, err := c.CreateDatabaseUser(ctx, "main", apiclient.DatabaseUserCreateRequest{Name: "report_ro", Preset: "read_only"}); err != nil {
		t.Fatalf("create database user: %v", err)
	}
	// The fake container has no address, so 409 proves the request passed authorization over the pinned websocket.
	if _, err := c.DialDatabaseTunnel(ctx, "main"); err == nil || !strings.Contains(err.Error(), "409") {
		t.Fatalf("database tunnel: %v", err)
	}
	if _, err := c.CreateApp(ctx, apiclient.AppResource{Name: "folder", Image: "img:v1", Port: 3000, Env: map[string]string{"A": "b"}}); err != nil {
		t.Fatalf("create app: %v", err)
	}
	for _, r := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/apps"}, {http.MethodGet, "/api/v1/apps/folder"},
		{http.MethodGet, "/api/v1/databases/fresh"}, {http.MethodGet, "/api/v1/apps/folder/uploads"},
		{http.MethodPost, "/api/v1/apps/folder/uploads"}, {http.MethodPost, "/api/v1/apps/folder/builds"},
		{http.MethodGet, "/api/v1/apps/folder/deploys"},
	} {
		if code, body := localStatus(t, s.base, r.method, r.path, "{}", creds.Token, nil); code == http.StatusUnauthorized || code == http.StatusForbidden || code == http.StatusNotFound && r.method == http.MethodGet {
			t.Errorf("%s %s refused: %d %s", r.method, r.path, code, body)
		}
	}
	pols, err := db.ListPolicies(ctx)
	if err != nil || len(pols) != 1 {
		t.Fatalf("policies = %v %v", pols, err)
	}
	for _, r := range []struct {
		method, path, body string
		want               int
	}{
		{http.MethodPost, "/api/v1/auth/tokens", `{"name":"x","abilities":["root"]}`, http.StatusUnauthorized},
		{http.MethodGet, "/api/v1/auth/tokens", "", http.StatusForbidden},
		{http.MethodPost, "/api/v1/tokens/bulk-revoke", `{}`, http.StatusUnauthorized},
		{http.MethodPost, "/api/v1/invites", `{"email":"e@x.test","abilities":["read"]}`, http.StatusForbidden},
		{http.MethodPut, "/api/v1/users/someone/abilities", `{"abilities":["root"]}`, http.StatusForbidden},
		{http.MethodDelete, "/api/v1/users/someone", "", http.StatusForbidden},
		{http.MethodPost, "/api/v1/iam/policies", `{"name":"x","document":{"Statement":[{"Effect":"Allow","Action":["*"],"Resource":["*"]}]}}`, http.StatusForbidden},
		{http.MethodPut, "/api/v1/iam/policies/" + pols[0].ID, `{}`, http.StatusForbidden},
		{http.MethodPost, "/api/v1/iam/policies/" + pols[0].ID + "/attachments", `{}`, http.StatusForbidden},
		{http.MethodGet, "/api/v1/apps/folder/tunnel", "", http.StatusForbidden},
		{http.MethodGet, "/api/v1/databases/main/users", "", http.StatusForbidden},
		{http.MethodDelete, "/api/v1/databases/main", "", http.StatusForbidden},
		{http.MethodPatch, "/api/v2/databases/main", `{}`, http.StatusForbidden},
		{http.MethodPut, "/api/v1/databases/main/resources", `{}`, http.StatusForbidden},
		{http.MethodPut, "/api/v1/databases/main/params", `{}`, http.StatusForbidden},
		{http.MethodPost, "/api/v1/databases/main/links", `{}`, http.StatusForbidden},
		{http.MethodPost, "/api/v1/databases/main/restore", `{}`, http.StatusForbidden},
		{http.MethodPost, "/api/v1/databases/main/pitr-restore", `{}`, http.StatusForbidden},
		{http.MethodPost, "/api/v1/databases/main/restore-as-new", `{}`, http.StatusForbidden},
		{http.MethodGet, "/api/v1/databases/main/import", "", http.StatusForbidden},
		{http.MethodPost, "/api/v1/databases/main/import", `{}`, http.StatusForbidden},
		{http.MethodPost, "/api/v1/databases/main/major-upgrade", `{}`, http.StatusForbidden},
		{http.MethodPost, "/api/v1/databases/main/major-upgrades/x/rollback", `{}`, http.StatusForbidden},
		{http.MethodDelete, "/api/v1/databases/main/major-upgrades/x/snapshot", "", http.StatusForbidden},
		{http.MethodPost, "/api/v1/databases/main/branches", `{}`, http.StatusForbidden},
		{http.MethodDelete, "/api/v1/databases/main/branches/b", "", http.StatusForbidden},
		{http.MethodPost, "/api/v1/databases/main/branches/b/reset", `{}`, http.StatusForbidden},
		{http.MethodPost, "/api/v1/databases/main/branches/b/promote", `{}`, http.StatusForbidden},
		{http.MethodPost, "/api/v1/databases/main/credentials/reveal", `{}`, http.StatusForbidden},
		{http.MethodPost, "/api/v1/databases/main/query", `{"sql":"select 1"}`, http.StatusForbidden},
		{http.MethodPost, "/api/v1/databases/main/query/write", `{"sql":"drop table x"}`, http.StatusForbidden},
		{http.MethodGet, "/api/v1/databases/main/schema", "", http.StatusForbidden},
		{http.MethodPost, "/api/v1/databases/main/access/grants", `{}`, http.StatusForbidden},
		{http.MethodPost, "/api/v1/databases/main/access/temp", `{}`, http.StatusForbidden},
		{http.MethodPost, "/api/v1/databases/main/users/report_ro/rotate", "", http.StatusForbidden},
		{http.MethodDelete, "/api/v1/databases/main/users/report_ro", "", http.StatusForbidden},
		{http.MethodPut, "/api/v1/databases/main/password-rotation/policy", `{}`, http.StatusForbidden},
		{http.MethodPut, "/api/v1/databases/main/network/rules", `{}`, http.StatusForbidden},
		{http.MethodPost, "/api/v1/databases/main/network/make-private", `{}`, http.StatusForbidden},
		{http.MethodPut, "/api/v1/databases/main/network/scope", `{}`, http.StatusForbidden},
		{http.MethodPut, "/api/v1/databases/main/tls", `{}`, http.StatusForbidden},
		{http.MethodPut, "/api/v1/databases/main/public-access", `{}`, http.StatusForbidden},
		{http.MethodPost, "/api/v1/databases/main/move", `{}`, http.StatusForbidden},
		{http.MethodPut, "/api/v1/databases/main/placement", `{}`, http.StatusForbidden},
		{http.MethodPut, "/api/v1/databases/main/node", `{}`, http.StatusForbidden},
		{http.MethodPost, "/api/v1/databases/main/stop", "", http.StatusForbidden},
		{http.MethodPost, "/api/v1/databases/bulk", `{"action":"delete","names":["main"]}`, http.StatusForbidden},
		{http.MethodGet, "/api/v1/external-databases/main/password", "", http.StatusForbidden},
	} {
		if code, body := localStatus(t, s.base, r.method, r.path, r.body, creds.Token, nil); code != r.want {
			t.Errorf("%s %s = %d, want %d: %s", r.method, r.path, code, r.want, body)
		}
	}
}

func TestLocalLoginAgainRevokesOnlyItsOwnTokenAndResetsPolicy(t *testing.T) {
	s, db, _ := newLocalLoginServer(t)
	_, first, _ := s.login(t)
	ctx := context.Background()
	pols, err := db.ListPolicies(ctx)
	if err != nil || len(pols) != 1 {
		t.Fatalf("policies = %v %v", pols, err)
	}
	wide := `{"Statement":[{"Effect":"Allow","Action":["*"],"Resource":["*"]}]}`
	if err := db.UpdatePolicy(ctx, pols[0].ID, pols[0].Name, "", wide); err != nil {
		t.Fatal(err)
	}
	// Someone else's token with the same name, also holding the policy.
	const other = "other-machine-token"
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "tok_other", Name: apiclient.LocalLoginTokenName, TokenHash: hashToken(other), Abilities: []string{AbilityRead}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_other", pols[0].ID, store.PrincipalTypeToken, "tok_other"); err != nil {
		t.Fatal(err)
	}
	got, second, _ := s.login(t)
	if got.Revoked != 1 || second.Token == first.Token || second.TokenID != got.TokenID || second.TokenExpiresAt == "" {
		t.Fatalf("login = %+v", got)
	}
	for token, want := range map[string]int{first.Token: http.StatusUnauthorized, second.Token: http.StatusOK, other: http.StatusOK} {
		if code, body := localStatus(t, s.base, http.MethodGet, "/api/v1/apps", "", token, nil); code != want {
			t.Errorf("status = %d, want %d: %s", code, want, body)
		}
	}
	after, err := db.ListPolicies(ctx)
	if err != nil || len(after) != 1 || strings.Contains(after[0].Document, `"*"`) {
		t.Fatalf("policy not reset: %v %v", after, err)
	}
	attached, err := db.ListAttachmentsForPolicy(ctx, after[0].ID)
	if err != nil || len(attached) != 1 || attached[0].PrincipalID != got.TokenID {
		t.Fatalf("attachments = %+v %v", attached, err)
	}
}

func TestLocalAppURLUsesForwardedPort(t *testing.T) {
	t.Setenv("APP_LOCAL_MODE", "1")
	rt, _ := newTestRouter(t)
	rt.doctorHTTPPort = 80
	for env, want := range map[string]string{"": "http://web.localhost", "8899": "http://web.localhost:8899", "junk": "http://web.localhost"} {
		t.Setenv("APP_LOCAL_PUBLIC_HTTP_PORT", env)
		if got, ok := rt.localAppURL("web.localhost"); !ok || got != want {
			t.Errorf("port %q: url = %q, want %q", env, got, want)
		}
	}
}
