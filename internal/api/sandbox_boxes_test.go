package api

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/sandbox"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

func TestSandboxAccountRoutesNeverReturnTheKey(t *testing.T) {
	const key = "ik_api_test_key_value"
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"login":"dana"}`))
	}))
	defer provider.Close()

	var logs bytes.Buffer
	rt, db := newTestRouter(t)
	rt.logger = slog.New(slog.NewTextHandler(&logs, nil))
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	rt.sandboxHub = sandbox.NewService(SandboxHubStore(db), secrets.NewManager(db, mk), provider.URL)

	root := sandboxTestToken(t, db, "root-t", AbilityRoot)
	writer := sandboxTestToken(t, db, "write-t", AbilityWrite)
	do := func(token, method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec
	}
	add := `{"name":"main","provider":"instabox","api_key":"` + key + `"}`

	if rec := do(writer, "POST", "/api/v1/sandbox/accounts", add); rec.Code != http.StatusForbidden {
		t.Fatalf("non-root add = %d", rec.Code)
	}
	rec := do(root, "POST", "/api/v1/sandbox/accounts", strings.Replace(add, key, "ik_bad_value", 1))
	if rec.Code != http.StatusBadRequest || strings.Contains(rec.Body.String(), "ik_bad_value") {
		t.Fatalf("bad key = %d %s", rec.Code, rec.Body)
	}
	added := do(root, "POST", "/api/v1/sandbox/accounts", add)
	if added.Code != http.StatusCreated {
		t.Fatalf("add = %d %s", added.Code, added.Body)
	}
	listed := do(root, "GET", "/api/v1/sandbox/accounts", "")
	if !strings.Contains(listed.Body.String(), `"login":"dana"`) {
		t.Fatalf("list = %d %s", listed.Code, listed.Body)
	}
	for _, s := range []string{added.Body.String(), listed.Body.String(), logs.String()} {
		if strings.Contains(s, key) {
			t.Fatalf("key leaked: %s", s)
		}
	}
}

func TestSandboxPrivatePortAnsweredPublicIsRefusedAndAudited(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/me":
			_, _ = w.Write([]byte(`{"login":"dana"}`))
		case r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"id":"a","state":"running","metadata":{"managed_by":"levelrail"}}`))
		default:
			_, _ = w.Write([]byte(`{"url":"https://8080-a.example","access":"public"}`))
		}
	}))
	defer provider.Close()
	rt, db := newTestRouter(t)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	rt.sandboxHub = sandbox.NewService(SandboxHubStore(db), secrets.NewManager(db, mk), provider.URL)
	a, err := rt.sandboxHub.AddAccount(context.Background(), "main", sandbox.ProviderInstaBox, "ik_api_test_key_value")
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sandbox/accounts/"+a.ID+"/boxes/a/ports", strings.NewReader(`{"port":8080}`))
	req.Header.Set("Authorization", "Bearer "+sandboxTestToken(t, db, "root-p", AbilityRoot))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadGateway || strings.Contains(rec.Body.String(), "8080-a.example") {
		t.Fatalf("expose = %d %s", rec.Code, rec.Body)
	}
	entries, err := db.ListAuditEntries(context.Background(), 20, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Action == "sandbox.box.expose" && strings.Contains(e.Detail, `"requested":"private"`) && strings.Contains(e.Detail, `"access":"public"`) {
			return
		}
	}
	t.Fatalf("refusal not audited with both values: %+v", entries)
}

func TestSandboxPrivatePortLinkIsNeverCachedOrAudited(t *testing.T) {
	const link = "https://8080-a.example/?t=one-time-marker"
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/me":
			_, _ = w.Write([]byte(`{"login":"dana"}`))
		case r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"id":"a","state":"running","metadata":{"managed_by":"levelrail"}}`))
		default:
			_, _ = w.Write([]byte(`{"url":"https://8080-a.example","access":"private","tokenUrl":"` + link + `"}`))
		}
	}))
	defer provider.Close()
	rt, db := newTestRouter(t)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	rt.sandboxHub = sandbox.NewService(SandboxHubStore(db), secrets.NewManager(db, mk), provider.URL)
	a, err := rt.sandboxHub.AddAccount(context.Background(), "main", sandbox.ProviderInstaBox, "ik_api_test_key_value")
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sandbox/accounts/"+a.ID+"/boxes/a/ports", strings.NewReader(`{"port":8080}`))
	req.Header.Set("Authorization", "Bearer "+sandboxTestToken(t, db, "root-p", AbilityRoot))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "one-time-marker") || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("expose = %d cache=%q %s", rec.Code, rec.Header().Get("Cache-Control"), rec.Body)
	}
	entries, err := db.ListAuditEntries(context.Background(), 20, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	audited := false
	for _, e := range entries {
		audited = audited || e.Action == "sandbox.box.expose"
		if strings.Contains(e.Detail, "one-time-marker") || strings.Contains(e.Path, "one-time-marker") {
			t.Fatalf("link recorded: %+v", e)
		}
	}
	if !audited {
		t.Fatalf("expose not audited: %+v", entries)
	}
}

func TestSandboxLostRepliesAreAuditedAfterTheCallerLeaves(t *testing.T) {
	var leave context.CancelFunc
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/me":
			_, _ = w.Write([]byte(`{"login":"dana"}`))
		case r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"id":"a","state":"running","metadata":{"managed_by":"levelrail"}}`))
		case r.Method == http.MethodDelete && !strings.Contains(r.URL.Path, "/ports/"):
			_, _ = w.Write([]byte(`{}`))
		default:
			leave()
			panic(http.ErrAbortHandler)
		}
	}))
	defer provider.Close()
	rt, db := newTestRouter(t)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	rt.sandboxHub = sandbox.NewService(SandboxHubStore(db), secrets.NewManager(db, mk), provider.URL)
	a, err := rt.sandboxHub.AddAccount(context.Background(), "main", sandbox.ProviderInstaBox, "ik_api_test_key_value")
	if err != nil {
		t.Fatal(err)
	}
	token := sandboxTestToken(t, db, "root-p", AbilityRoot)
	base := "/api/v1/sandbox/accounts/" + a.ID + "/boxes/a/"
	for path, body := range map[string]string{"exec": `{"command":"echo marker-command"}`, "ports": `{"port":8080}`} {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		leave = cancel
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, base+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusBadGateway {
			t.Fatalf("%s = %d %s", path, rec.Code, rec.Body)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	leave = cancel
	req := httptest.NewRequestWithContext(ctx, http.MethodDelete, base+"ports/8080", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("unexpose = %d %s", rec.Code, rec.Body)
	}
	entries, err := db.ListAuditEntries(context.Background(), 20, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, e := range entries {
		if strings.Contains(e.Detail, "marker-command") {
			t.Fatalf("command recorded: %s", e.Detail)
		}
		got[e.Action] += e.Detail
	}
	if !strings.Contains(got["sandbox.box.exec"], `"failed":true`) || !strings.Contains(got["sandbox.box.expose"], `"unconfirmed":true`) ||
		!strings.Contains(got["sandbox.box.unexpose"], `"unconfirmed":true`) {
		t.Fatalf("attempts not audited: %+v", entries)
	}
}

func sandboxTestToken(t *testing.T, db *store.DB, id, ability string) string {
	t.Helper()
	plain := "tok-" + id
	err := db.SaveAPIToken(context.Background(), store.APIToken{ID: id, Name: id, TokenHash: hashToken(plain), Abilities: []string{ability}})
	if err != nil {
		t.Fatal(err)
	}
	return plain
}

func TestSandboxPlanIsRootOnlyAndCarriesNoIdentity(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/me" {
			_, _ = w.Write([]byte(`{"login":"dana","email":"dana@example.com","cardRequired":true,"org":{"id":"org_secret","tier":"free"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"limits":{"maxMachines":1}}`))
	}))
	defer provider.Close()
	rt, db := newTestRouter(t)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	rt.sandboxHub = sandbox.NewService(SandboxHubStore(db), secrets.NewManager(db, mk), provider.URL)
	a, err := rt.sandboxHub.AddAccount(context.Background(), "main", sandbox.ProviderInstaBox, "ik_api_test_key_value")
	if err != nil {
		t.Fatal(err)
	}
	get := func(token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/sandbox/accounts/"+a.ID+"/plan", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec
	}
	if rec := get(sandboxTestToken(t, db, "write-plan", AbilityWrite)); rec.Code != http.StatusForbidden {
		t.Fatalf("non-root plan = %d", rec.Code)
	}
	rec := get(sandboxTestToken(t, db, "root-plan", AbilityRoot))
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, `"max_boxes":1`) || !strings.Contains(body, `"billing_url":"https://dashboard.instabox.sh/card"`) {
		t.Fatalf("plan = %d %s", rec.Code, body)
	}
	if strings.Contains(body, "dana") || strings.Contains(body, "org_secret") {
		t.Fatalf("identity leaked: %s", body)
	}
}

func TestSandboxCreateRefusalCarriesTheProviderCode(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/me":
			_, _ = w.Write([]byte(`{"login":"dana"}`))
		case r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"machines":[]}`))
		default:
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":{"code":"card_required","message":"add a card"}}`))
		}
	}))
	defer provider.Close()
	rt, db := newTestRouter(t)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	rt.sandboxHub = sandbox.NewService(SandboxHubStore(db), secrets.NewManager(db, mk), provider.URL)
	a, err := rt.sandboxHub.AddAccount(context.Background(), "main", sandbox.ProviderInstaBox, "ibk_api_test_key_value")
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sandbox/accounts/"+a.ID+"/boxes", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer "+sandboxTestToken(t, db, "root-c", AbilityRoot))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusPaymentRequired || !strings.Contains(rec.Body.String(), `"code":"card_required"`) {
		t.Fatalf("create = %d %s", rec.Code, rec.Body)
	}
}
