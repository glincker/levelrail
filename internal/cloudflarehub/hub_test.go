package cloudflarehub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type memStore struct {
	hub    *store.CloudflareHub
	expiry *time.Time
}

func (m *memStore) GetCloudflareHub(context.Context) (*store.CloudflareHub, error) {
	if m.hub == nil {
		return nil, store.ErrCloudflareHubNotFound
	}
	return m.hub, nil
}
func (m *memStore) GetCloudflareAccount(_ context.Context, id string) (*store.CloudflareAccount, error) {
	if m.hub == nil || id != store.CloudflarePrimaryAccountID {
		return nil, store.ErrCloudflareAccountNotFound
	}
	return &store.CloudflareAccount{ID: id, CloudflareHub: *m.hub}, nil
}
func (m *memStore) ListCloudflareAccounts(ctx context.Context) ([]store.CloudflareAccount, error) {
	a, err := m.GetCloudflareAccount(ctx, store.CloudflarePrimaryAccountID)
	if err != nil {
		return nil, nil
	}
	return []store.CloudflareAccount{*a}, nil
}
func (m *memStore) SaveCloudflareAccount(_ context.Context, a store.CloudflareAccount) error {
	m.hub = &a.CloudflareHub
	return nil
}
func (m *memStore) RenameCloudflareAccount(context.Context, string, string) error { return nil }
func (m *memStore) SetCloudflareAccountZones(context.Context, string, []string, time.Time) error {
	return nil
}
func (m *memStore) DeleteCloudflareAccount(context.Context, string) error { m.hub = nil; return nil }
func (m *memStore) SetSecretExpiry(_ context.Context, _, _ string, t *time.Time) error {
	m.expiry = t
	return nil
}

type memSecrets struct{ val string }

func (m *memSecrets) SetValue(_ context.Context, _, _, v string) error { m.val = v; return nil }
func (m *memSecrets) Resolve(context.Context, string, string) (string, error) {
	return m.val, nil
}
func (m *memSecrets) DeleteValue(context.Context, string, string) error { m.val = ""; return nil }
func (m *memSecrets) DeleteAll(context.Context, string) error           { m.val = ""; return nil }

// fakeCF answers a user token that cannot read its own details: zones, DNS and tunnels work,
// R2 is denied, the first Pages call is rate limited once.
func fakeCF(t *testing.T, rateLimited *int) *httptest.Server {
	t.Helper()
	ok := func(w http.ResponseWriter, result string) {
		_, _ = fmt.Fprintf(w, `{"success":true,"result":%s}`, result)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok-test" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.URL.Path == "/user/tokens/verify":
			ok(w, `{"id":"tid","status":"active","expires_on":"2099-01-01T00:00:00Z"}`)
		case strings.HasPrefix(r.URL.Path, "/user/tokens/tid"):
			w.WriteHeader(http.StatusForbidden)
		case r.URL.Path == "/accounts":
			ok(w, `[{"id":"acc1"}]`)
		case r.URL.Path == "/zones":
			ok(w, `[{"id":"z1","account":{"id":"acc1"}}]`)
		case r.URL.Path == "/zones/z1/dns_records", r.URL.Path == "/accounts/acc1/cfd_tunnel":
			ok(w, `[]`)
		case r.URL.Path == "/accounts/acc1/pages/projects":
			if *rateLimited == 0 {
				*rateLimited++
				w.Header().Set("Retry-After", "1")
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			ok(w, `[]`)
		default:
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newTestService(t *testing.T) (*Service, *memStore, *memSecrets, *int) {
	limited := 0
	srv := fakeCF(t, &limited)
	in := &Inspector{BaseURL: srv.URL, HTTP: srv.Client(), Sleep: func(time.Duration) {}, Now: time.Now}
	st, sec := &memStore{}, &memSecrets{}
	return New(st, sec, in), st, sec, &limited
}

func TestConnectMatrixExpiryAndFallback(t *testing.T) {
	svc, st, sec, limited := newTestService(t)
	ctx := context.Background()
	got, err := svc.Connect(ctx, "  tok-test\n")
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	if !got.Connected || got.Check.TokenType != TypeUser || got.Check.PermissionsReadable {
		t.Fatalf("unexpected status: %+v", got.Check)
	}
	if *limited != 1 {
		t.Fatalf("429 was not retried: %d", *limited)
	}
	byName := map[string]Feature{}
	for _, f := range got.Check.Features {
		byName[f.Feature] = f
		if f.EditProven {
			t.Fatalf("%s claims edit proof", f.Feature)
		}
	}
	if !byName[FeatureDNS].Enabled || byName[FeatureDNS].Evidence != EvidenceProbeOK {
		t.Fatalf("dns: %+v", byName[FeatureDNS])
	}
	if r2 := byName[FeatureR2]; r2.Enabled || r2.Evidence != EvidenceProbeDenied || r2.MissingScope != "Account: Workers R2 Storage: Edit" {
		t.Fatalf("r2: %+v", r2)
	}
	if !byName[FeaturePages].Enabled {
		t.Fatalf("pages after retry: %+v", byName[FeaturePages])
	}
	if cp, found := byName[FeatureCachePurge]; !found || cp.Enabled || cp.Evidence != EvidenceUnknown {
		t.Fatalf("cache purge has no probe and must stay unknown without readable groups: %+v", cp)
	}
	if st.expiry == nil || st.expiry.Year() != 2099 {
		t.Fatalf("expiry not fed to secret expiry: %v", st.expiry)
	}
	if tok, _ := svc.TokenFor(ctx, FeatureDNS); tok != "tok-test" {
		t.Fatal("dns fallback should return the hub token")
	}
	if tok, _ := svc.TokenFor(ctx, FeatureR2); tok != "" {
		t.Fatal("r2 is not enabled, fallback must be empty")
	}
	if err := svc.Disconnect(ctx); err != nil || sec.val != "" || st.hub != nil {
		t.Fatalf("disconnect left state: %v", err)
	}
	if tok, _ := svc.TokenFor(ctx, FeatureDNS); tok != "" {
		t.Fatal("no fallback after disconnect")
	}
}

func TestNormalizeTokenRefusesGlobalKey(t *testing.T) {
	for _, in := range []string{"me@example.com:abcdef", "0123456789abcdef0123456789abcdef01234", "a b"} {
		if _, err := NormalizeToken(in); !errors.Is(err, ErrGlobalKey) {
			t.Errorf("%q: want ErrGlobalKey, got %v", in, err)
		}
	}
	if _, err := NormalizeToken("  "); !errors.Is(err, ErrEmptyToken) {
		t.Error("blank must be ErrEmptyToken")
	}
}

func TestConnectRejectsInactiveToken(t *testing.T) {
	svc, st, _, _ := newTestService(t)
	if _, err := svc.Connect(context.Background(), "wrong-token"); !errors.Is(err, ErrInvalidToken) || st.hub != nil {
		t.Fatalf("want ErrInvalidToken and nothing stored, got %v", err)
	}
}

// rollCF fakes the roll flow: the stored token tok-test rolls to tok-new.
func rollCF(t *testing.T, tokenCode int, account bool) *Service {
	t.Helper()
	var rolled bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		want := "Bearer tok-test"
		if rolled {
			want = "Bearer tok-new"
		}
		if r.Header.Get("Authorization") != want {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/user/tokens/tid/value":
			if tokenCode != http.StatusOK {
				w.WriteHeader(tokenCode)
				return
			}
			rolled = true
			_, _ = fmt.Fprint(w, `{"success":true,"result":"tok-new"}`)
		case r.URL.Path == "/user/tokens/verify" && !account:
			_, _ = fmt.Fprint(w, `{"success":true,"result":{"id":"tid","status":"active"}}`)
		case r.URL.Path == "/user/tokens/tid":
			_, _ = fmt.Fprint(w, `{"success":true,"result":{"policies":[{"effect":"allow","permission_groups":[{"name":"API Tokens Write"}]}]}}`)
		case r.URL.Path == "/accounts":
			_, _ = fmt.Fprint(w, `[]`)
		default:
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	t.Cleanup(srv.Close)
	in := &Inspector{BaseURL: srv.URL, HTTP: srv.Client(), Sleep: func(time.Duration) {}, Now: time.Now}
	st := &memStore{hub: &store.CloudflareHub{}}
	return New(st, &memSecrets{val: "tok-test"}, in)
}

func TestRollStoresNewValueAndRechecks(t *testing.T) {
	svc := rollCF(t, http.StatusOK, false)
	sec := svc.secrets.(*memSecrets)
	got, err := svc.Roll(context.Background())
	if err != nil {
		t.Fatalf("roll: %v", err)
	}
	if sec.val != "tok-new" {
		t.Fatalf("new value not stored: %q", sec.val)
	}
	if !got.Connected || got.Check == nil || !got.Check.Valid {
		t.Fatalf("recheck with the new value failed: %+v", got)
	}
	var roll Feature
	for _, f := range got.Check.Features {
		if f.Feature == FeatureTokenRoll {
			roll = f
		}
	}
	if !roll.Enabled || roll.Evidence != EvidenceGranted {
		t.Fatalf("token_roll row: %+v", roll)
	}
	body, _ := json.Marshal(got)
	if strings.Contains(string(body), "tok-new") || strings.Contains(string(body), "tok-test") {
		t.Fatal("a token value reached the response body")
	}
}

func TestRollForbiddenAndAccountTokenAreCannotRoll(t *testing.T) {
	for name, svc := range map[string]*Service{
		"forbidden": rollCF(t, http.StatusForbidden, false),
		"account":   rollCF(t, http.StatusOK, true),
	} {
		if _, err := svc.Roll(context.Background()); !errors.Is(err, ErrCannotRoll) {
			t.Errorf("%s: want ErrCannotRoll, got %v", name, err)
		}
		if svc.secrets.(*memSecrets).val != "tok-test" {
			t.Errorf("%s: stored value changed", name)
		}
	}
}
