package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

// fakeExistingApp is embedded in fakeGitHubAppClient.
type fakeExistingApp struct {
	app        githubapp.AppInfo
	appErr     error
	appInstall []githubapp.InstallationInfo
	hookURL    string
	setHookURL string
	setHookSec string
	hookErr    error
	beforeHook func()
}

func (f *fakeExistingApp) GetApp(context.Context, string, string) (githubapp.AppInfo, error) {
	return f.app, f.appErr
}

func (f *fakeExistingApp) GetHookConfigURL(context.Context, string, string) (string, error) {
	return f.hookURL, nil
}

func (f *fakeExistingApp) UpdateHookConfig(ctx context.Context, _, _, hookURL, secret string) error {
	if f.beforeHook != nil {
		f.beforeHook()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	f.setHookURL, f.setHookSec = hookURL, secret
	return f.hookErr
}

func (f *fakeExistingApp) ListAppInstallations(context.Context, string, string) ([]githubapp.InstallationInfo, bool, error) {
	return f.appInstall, false, nil
}

func existingAppFake() *fakeGitHubAppClient {
	return &fakeGitHubAppClient{fakeExistingApp: fakeExistingApp{
		app: githubapp.AppInfo{
			ID: 7, ClientID: "Iv1.x", Slug: "demo", Name: "Demo", OwnerLogin: "acme",
			Permissions: map[string]string{"contents": "read", "metadata": "read", "checks": "read"},
		},
		appInstall: []githubapp.InstallationInfo{
			{ID: 1, AppID: 7, AccountLogin: "stranger", AccountType: "user"},
			{ID: 2, AppID: 7, AccountLogin: "acme", AccountType: "organization"},
		},
		hookURL: "https://other.example.com/hook",
	}}
}

func existingAppCall(t *testing.T, rt *Router, cookie *http.Cookie, path, pemKey, extra string) *httptest.ResponseRecorder {
	t.Helper()
	body := `{"app_id":7,"private_key":` + jsonString(pemKey) + extra + `}`
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, path, body))
	if strings.Contains(rec.Body.String(), "PRIVATE KEY-----") {
		t.Fatalf("response echoes the private key: %s", rec.Body.String())
	}
	return rec
}

func TestExistingGitHubApp(t *testing.T) {
	const preview, connect = "/api/v1/github-app/existing/preview", "/api/v1/github-app/existing"
	secrets := newFakeGitHubAppSecrets()
	client := existingAppFake()
	rt, db := newTestRouterWithGitHubApp(t, secrets, client)
	public := true
	rt.githubAppPublicProbe = func(context.Context, string, string) *bool { return &public }
	cookie := loginTestSession(t, rt, db)
	setPrimaryDomain(t, db)
	key := testRSAPrivateKeyPEM(t)
	ctx := context.Background()

	// The fake vault holds no data key, and the sealed key's row needs one.
	if err := db.SaveServiceDEK(ctx, store.GitHubAppSecretsKey(), []byte("dek")); err != nil {
		t.Fatal(err)
	}

	rec := existingAppCall(t, rt, cookie, preview, key, "")
	var got gitHubAppExistingResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("preview = %d %s", rec.Code, rec.Body.String())
	}
	if got.Connected || got.WebhookURL != client.hookURL || len(got.Installations) != 2 {
		t.Errorf("preview = %+v", got)
	}
	gaps := map[string]bool{}
	for _, g := range got.MissingPermissions {
		gaps[g.Name] = true
	}
	if !gaps["checks"] || gaps["contents"] {
		t.Errorf("missing = %+v", got.MissingPermissions)
	}
	if len(secrets.values) != 0 {
		t.Error("preview stored a secret")
	}

	rec = existingAppCall(t, rt, cookie, connect, key, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("connect = %d %s", rec.Code, rec.Body.String())
	}
	if client.setHookURL != "" {
		t.Error("webhook changed without confirm")
	}
	rows, err := db.ListGitHubAppInstallations(ctx)
	if err != nil || len(rows) != 1 || rows[0].AccountLogin != "acme" {
		t.Errorf("installations of a public app = %+v, %v; want only the owner's", rows, err)
	}

	if rec = existingAppCall(t, rt, cookie, connect, key, ""); rec.Code != http.StatusConflict {
		t.Errorf("reconnect without replace = %d, want 409", rec.Code)
	}

	secrets.values[store.GitHubAppSecretsKey()+"|client_secret"] = "keep"
	rec = existingAppCall(t, rt, cookie, connect, key, `,"replace":true,"connected_app_id":7,"update_webhook":true`)
	if rec.Code != http.StatusOK {
		t.Fatalf("replace = %d %s", rec.Code, rec.Body.String())
	}
	if client.setHookURL != "https://"+testPrimaryDomain+githubHookPath {
		t.Errorf("hook url = %q", client.setHookURL)
	}
	if secrets.values[store.GitHubAppSecretsKey()+"|webhook_secret"] != client.setHookSec || client.setHookSec == "" {
		t.Error("stored webhook secret does not match the one sent to github")
	}
	if secrets.values[store.GitHubAppSecretsKey()+"|client_secret"] != "keep" {
		t.Error("key rotation dropped the client secret")
	}
	if strings.Contains(rec.Body.String(), client.setHookSec) {
		t.Error("response echoes the webhook secret")
	}
}

// connectedExistingAppRouter starts with the App oldID connected, one known
// installation (id 1, a stranger's) and real encrypted secrets.
func connectedExistingAppRouter(t *testing.T, oldID int64) (*Router, *store.DB, *fakeGitHubAppClient, *secrets.Manager) {
	t.Helper()
	db := openTestDB(t)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	vault := secrets.NewManager(db, mk)
	client := existingAppFake()
	rt := NewRouter(discardLogger(), testBrand(), db, WithGitHubAppSecrets(vault))
	rt.githubAppClient = client
	public := true
	rt.githubAppPublicProbe = func(context.Context, string, string) *bool { return &public }
	setPrimaryDomain(t, db)
	ctx := context.Background()
	if err := db.SaveGitHubAppConnection(ctx, store.GitHubAppConnection{AppID: oldID, ClientID: "old", InstanceURL: "https://github.com", CreatedAt: "2026-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertGitHubAppInstallation(ctx, 1, "stranger", "user"); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"private_key", "client_secret", "webhook_secret"} {
		if err := vault.SetValue(ctx, store.GitHubAppSecretsKey(), k, "old"); err != nil {
			t.Fatal(err)
		}
	}
	return rt, db, client, vault
}

func TestExistingGitHubApp_ReplaceSurvivesClientDisconnect(t *testing.T) {
	rt, db, _, vault := connectedExistingAppRouter(t, 5)
	cookie := loginTestSession(t, rt, db)
	key := testRSAPrivateKeyPEM(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	secretsKey := store.GitHubAppSecretsKey()
	public := true
	rt.githubAppPublicProbe = func(context.Context, string, string) *bool {
		if v, err := vault.Resolve(context.Background(), secretsKey, "private_key"); err != nil || v != "old" {
			t.Errorf("private key during the probe = %q, %v; want the previous one", v, err)
		}
		cancel()
		return &public
	}
	body := `{"app_id":7,"private_key":` + jsonString(key) + `,"replace":true,"connected_app_id":5}`
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/github-app/existing", body).WithContext(ctx))

	bg := context.Background()
	if conn, err := db.GetGitHubAppConnection(bg); err != nil || conn.AppID != 7 {
		t.Fatalf("connection = %+v, %v; want app 7; body = %s", conn, err, rec.Body.String())
	}
	if v, err := vault.Resolve(bg, secretsKey, "private_key"); err != nil || v != strings.TrimSpace(key) {
		t.Errorf("stored private key does not belong to the new app (err %v)", err)
	}
	for _, k := range []string{"client_secret", "webhook_secret"} {
		if ok, err := vault.Exists(bg, secretsKey, k); err != nil || ok {
			t.Errorf("previous app's %s kept = %v, %v", k, ok, err)
		}
	}
}

func TestExistingGitHubApp_WebhookUpdateOutcome(t *testing.T) {
	cases := []struct {
		name                   string
		err                    error
		wantUpdated, wantKnown bool
		wantWarning            string
	}{
		{name: "client gone before github answers", wantUpdated: true, wantKnown: true},
		{name: "github refused", err: &gitprovider.APIError{StatusCode: http.StatusUnprocessableEntity}, wantKnown: true, wantWarning: "did not accept"},
		{name: "no answer", err: errors.New("connection reset"), wantWarning: "unknown"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, client, vault := connectedExistingAppRouter(t, 7)
			cookie := loginTestSession(t, rt, db)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			client.hookErr, client.beforeHook = tc.err, cancel
			body := `{"app_id":7,"private_key":` + jsonString(testRSAPrivateKeyPEM(t)) + `,"replace":true,"connected_app_id":7,"update_webhook":true}`
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/github-app/existing", body).WithContext(ctx))

			var got gitHubAppExistingResource
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
				t.Fatalf("connect = %d %s", rec.Code, rec.Body.String())
			}
			if got.WebhookUpdated != tc.wantUpdated || got.WebhookURLKnown != tc.wantKnown {
				t.Errorf("updated = %v known = %v, want %v %v", got.WebhookUpdated, got.WebhookURLKnown, tc.wantUpdated, tc.wantKnown)
			}
			if !strings.Contains(strings.Join(got.Warnings, "\n"), tc.wantWarning) {
				t.Errorf("warnings = %q, want %q", got.Warnings, tc.wantWarning)
			}
			want := "old"
			if tc.wantUpdated {
				want = client.setHookSec
			}
			if v, err := vault.Resolve(context.Background(), store.GitHubAppSecretsKey(), "webhook_secret"); err != nil || v != want {
				t.Errorf("stored webhook secret is not the expected one (err %v)", err)
			}
		})
	}
}

func TestExistingGitHubApp_ReplaceNeedsPreviewedApp(t *testing.T) {
	rt, db, _, vault := connectedExistingAppRouter(t, 5)
	cookie := loginTestSession(t, rt, db)
	key := testRSAPrivateKeyPEM(t)
	for _, extra := range []string{`,"replace":true`, `,"replace":true,"connected_app_id":6`} {
		if rec := existingAppCall(t, rt, cookie, "/api/v1/github-app/existing", key, extra); rec.Code != http.StatusConflict {
			t.Errorf("%s = %d %s, want 409", extra, rec.Code, rec.Body.String())
		}
	}
	if conn, err := db.GetGitHubAppConnection(context.Background()); err != nil || conn.AppID != 5 {
		t.Errorf("connection = %+v, %v; want app 5 kept", conn, err)
	}
	if v, err := vault.Resolve(context.Background(), store.GitHubAppSecretsKey(), "private_key"); err != nil || v != "old" {
		t.Errorf("refused replace changed the private key (err %v)", err)
	}
}

func TestExistingGitHubApp_KnownInstallationTrust(t *testing.T) {
	cases := []struct {
		name  string
		oldID int64
		want  string
	}{
		{"same app keeps a confirmed account", 7, "stranger acme"},
		{"another app's account is not trusted", 5, "acme"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, _, _ := connectedExistingAppRouter(t, tc.oldID)
			extra := `,"replace":true,"connected_app_id":` + strconv.FormatInt(tc.oldID, 10)
			rec := existingAppCall(t, rt, loginTestSession(t, rt, db), "/api/v1/github-app/existing", testRSAPrivateKeyPEM(t), extra)
			if rec.Code != http.StatusOK {
				t.Fatalf("replace = %d %s", rec.Code, rec.Body.String())
			}
			rows, err := db.ListGitHubAppInstallations(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			logins := make([]string, 0, len(rows))
			for _, r := range rows {
				logins = append(logins, r.AccountLogin)
			}
			if got := strings.Join(logins, " "); got != tc.want {
				t.Errorf("recorded = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestExistingGitHubApp_Refused(t *testing.T) {
	key := testRSAPrivateKeyPEM(t)
	cases := []struct {
		name, key string
		appErr    error
		extra     string
		want      int
	}{
		{name: "not a key", key: "nope", want: http.StatusBadRequest},
		{name: "rejected by github", key: key, appErr: &gitprovider.APIError{StatusCode: http.StatusUnauthorized, Body: "upstream-detail"}, want: http.StatusBadRequest},
		{name: "github down", key: key, appErr: &gitprovider.APIError{StatusCode: http.StatusInternalServerError, Body: "upstream-detail"}, want: http.StatusBadGateway},
		{name: "too large", key: strings.Repeat("a", defaultGitHubAppKeyMaxBytes), want: http.StatusRequestEntityTooLarge},
		{name: "webhook without primary domain", key: key, extra: `,"update_webhook":true`, want: http.StatusConflict},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			secrets := newFakeGitHubAppSecrets()
			client := existingAppFake()
			client.appErr = tc.appErr
			rt, db := newTestRouterWithGitHubApp(t, secrets, client)
			rec := existingAppCall(t, rt, loginTestSession(t, rt, db), "/api/v1/github-app/existing", tc.key, tc.extra)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d; body = %s", rec.Code, tc.want, rec.Body.String())
			}
			if strings.Contains(rec.Body.String(), "upstream-detail") || len(secrets.values) != 0 || client.setHookURL != "" {
				t.Errorf("refusal leaked or wrote: %s", rec.Body.String())
			}
		})
	}
}
