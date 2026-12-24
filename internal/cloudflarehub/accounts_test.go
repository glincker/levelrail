package cloudflarehub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

// zoneCF answers per token with the zones that token sees; an unknown token is refused.
type zoneCF struct {
	mu    sync.Mutex
	zones map[string][]string
	lists int
	// pending names zones reported as not active yet; down fails the listing of a token.
	pending map[string]bool
	down    string
}

func (z *zoneCF) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	z.mu.Lock()
	defer z.mu.Unlock()
	names, ok := z.zones[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
	if !ok {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	switch {
	case r.URL.Path == "/user/tokens/verify":
		_, _ = fmt.Fprint(w, `{"success":true,"result":{"id":"tid","status":"active","expires_on":"2099-01-01T00:00:00Z"}}`)
	case r.URL.Path == "/zones":
		if r.URL.Query().Get("page") != "" {
			z.lists++
		}
		if z.down != "" && r.Header.Get("Authorization") == "Bearer "+z.down {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		rows := []map[string]string{}
		for i, n := range names {
			status := "active"
			if z.pending[n] {
				status = "pending"
			}
			rows = append(rows, map[string]string{"id": fmt.Sprintf("z%d", i), "name": n, "status": status})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": rows})
	case strings.HasSuffix(r.URL.Path, "/dns_records"):
		_, _ = fmt.Fprint(w, `{"success":true,"result":[]}`)
	default:
		w.WriteHeader(http.StatusForbidden)
	}
}

func newAccountsService(t *testing.T, cf *zoneCF) (*Service, *store.DB, *secrets.Manager) {
	t.Helper()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(cf)
	t.Cleanup(srv.Close)
	sec := secrets.NewManager(db, mk)
	in := &Inspector{BaseURL: srv.URL, HTTP: srv.Client(), Sleep: func(time.Duration) {}, Now: time.Now}
	return New(db, sec, in).WithSecretNotFound(secrets.ErrValueNotFound).
		WithZonesTTL(func(context.Context) time.Duration { return time.Hour }), db, sec
}

func TestAccountsAreChosenByZone(t *testing.T) {
	cf := &zoneCF{zones: map[string][]string{"tok-acct-one": {"example.com"}, "tok-acct-two": {"sub.example.com", "other.dev"}}}
	svc, db, _ := newAccountsService(t, cf)
	ctx := context.Background()
	want := func(domain, token string) {
		t.Helper()
		if got, err := svc.TokenForZone(ctx, FeatureDNS, domain); err != nil || got != token {
			t.Fatalf("%s: wrong account, err = %v", domain, err)
		}
	}
	if _, err := svc.Connect(ctx, "tok-acct-one"); err != nil {
		t.Fatal(err)
	}
	want("anything.test", "tok-acct-one")
	if cf.lists != 0 {
		t.Fatal("a single account must not list zones")
	}
	added, err := svc.AddAccount(ctx, "Client", "tok-acct-two")
	if err != nil || added.Primary || added.Name != "Client" {
		t.Fatalf("add: %+v, %v", added, err)
	}
	want("app.example.com", "tok-acct-one")
	want("*.sub.example.com", "tok-acct-two")
	want("Other.dev.", "tok-acct-two")
	if cf.lists != 2 {
		t.Fatalf("zones listed %d times, want once per account", cf.lists)
	}
	if got, _ := svc.TokenFor(ctx, FeatureDNS); got != "tok-acct-one" {
		t.Fatal("single account callers must stay on the primary")
	}

	cf.mu.Lock()
	cf.zones["tok-acct-two"] = append(cf.zones["tok-acct-two"], "new.io")
	cf.mu.Unlock()
	want("www.new.io", "tok-acct-two")
	if _, err := svc.TokenForZone(ctx, FeatureDNS, "nobody.org"); !errors.Is(err, ErrNoAccountForZone) {
		t.Fatalf("unknown zone: %v", err)
	}

	rows, err := svc.Accounts(ctx)
	if err != nil || len(rows) != 2 || !rows[0].Primary {
		t.Fatalf("accounts: %d, %v", len(rows), err)
	}
	body, _ := json.Marshal(rows)
	stored, _ := db.ListCloudflareAccounts(ctx)
	if out := string(body) + fmt.Sprintf("%+v", stored); strings.Contains(out, "tok-acct") {
		t.Fatal("a token value left the secrets manager")
	}
}

func TestAddAndRemoveKeepOtherAccountTokens(t *testing.T) {
	cf := &zoneCF{zones: map[string][]string{"tok-keep-one": {"a.com"}, "tok-keep-two": {"b.com"}}}
	svc, db, sec := newAccountsService(t, cf)
	ctx := context.Background()
	first, err := svc.AddAccount(ctx, "", "tok-keep-one")
	if err != nil || !first.Primary {
		t.Fatalf("the first account must be the primary: %+v, %v", first, err)
	}
	if _, err := svc.AddAccount(ctx, strings.ToUpper(first.Name), "tok-keep-two"); !errors.Is(err, store.ErrCloudflareAccountExists) {
		t.Fatalf("taken name: %v", err)
	}
	if _, err := svc.AddAccount(ctx, "bad\nname", "tok-keep-two"); !errors.Is(err, ErrInvalidAccountName) {
		t.Fatalf("bad name: %v", err)
	}
	if _, err := svc.AddAccount(ctx, "Refused", "tok-unknown"); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("refused token: %v", err)
	}

	// A write that fails after the token was stored must drop only the new token and row.
	orig := svc.store
	svc.store = failingExpiry{orig}
	if _, err := svc.AddAccount(ctx, "Second", "tok-keep-two"); err == nil {
		t.Fatal("want the store error")
	}
	addCtx, cancel := context.WithCancel(ctx)
	svc.store = cancellingExpiry{orig, cancel}
	if _, err := svc.AddAccount(addCtx, "Second", "tok-keep-two"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled add: %v", err)
	}
	svc.store = orig
	if rows, _ := db.ListCloudflareAccounts(ctx); len(rows) != 1 {
		t.Fatalf("failed add left %d accounts", len(rows))
	}
	if keys, _ := sec.ListKeys(ctx, SecretService); len(keys) != 1 {
		t.Fatalf("failed add left %d tokens", len(keys))
	}

	second, err := svc.AddAccount(ctx, "Second", "tok-keep-two")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Disconnect(ctx); err != nil {
		t.Fatal(err)
	}
	if st, err := svc.Status(ctx); err != nil || st.Connected {
		t.Fatalf("another account took the primary slot: %v", err)
	}
	if got, err := svc.TokenForZone(ctx, FeatureDNS, "b.com"); err != nil || got != "tok-keep-two" {
		t.Fatalf("disconnecting the primary broke the other account: %v", err)
	}
	if err := svc.RemoveAccount(ctx, second.ID); err != nil {
		t.Fatal(err)
	}
	if keys, _ := sec.ListKeys(ctx, SecretService); len(keys) != 0 {
		t.Fatalf("%d tokens left after removing every account", len(keys))
	}
	if err := svc.RemoveAccount(ctx, second.ID); !errors.Is(err, store.ErrCloudflareAccountNotFound) {
		t.Fatalf("remove twice: %v", err)
	}
}

type failingExpiry struct{ Store }

func (failingExpiry) SetSecretExpiry(context.Context, string, string, *time.Time) error {
	return errors.New("disk full")
}

// cancellingExpiry stands for a caller that goes away after the token and row were written.
type cancellingExpiry struct {
	Store
	cancel context.CancelFunc
}

func (c cancellingExpiry) SetSecretExpiry(ctx context.Context, _, _ string, _ *time.Time) error {
	c.cancel()
	return ctx.Err()
}

func TestZoneListingsExpireAndFailClosed(t *testing.T) {
	cf := &zoneCF{
		zones:   map[string][]string{"tok-zone-one": {"example.com"}, "tok-zone-two": {"app.example.com", "moved.dev"}},
		pending: map[string]bool{"app.example.com": true},
	}
	svc, _, _ := newAccountsService(t, cf)
	ttl := time.Hour
	svc.WithZonesTTL(func(context.Context) time.Duration { return ttl })
	ctx := context.Background()
	if _, err := svc.Connect(ctx, "tok-zone-one"); err != nil {
		t.Fatal(err)
	}
	second, err := svc.AddAccount(ctx, "Client", "tok-zone-two")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := svc.TokenForZone(ctx, FeatureDNS, "app.example.com"); err != nil || got != "tok-zone-one" {
		t.Fatalf("a pending zone won over the active one: %v", err)
	}

	set := func(down string, two ...string) {
		cf.mu.Lock()
		defer cf.mu.Unlock()
		cf.down, cf.zones["tok-zone-two"] = down, two
	}
	set("tok-zone-two")
	if got, err := svc.TokenForZone(ctx, FeatureDNS, "moved.dev"); err != nil || got != "tok-zone-two" {
		t.Fatalf("a fresh listing must be reused: %v", err)
	}
	ttl = 0
	if got, err := svc.TokenForZone(ctx, FeatureDNS, "moved.dev"); err == nil || errors.Is(err, ErrNoAccountForZone) || got != "" {
		t.Fatalf("a failed listing must not fall back to stale zones: %v", err)
	}
	set("")
	if _, err := svc.TokenForZone(ctx, FeatureDNS, "moved.dev"); !errors.Is(err, ErrNoAccountForZone) {
		t.Fatalf("an expired listing was reused: %v", err)
	}

	// Only the primary may serve every domain on its own.
	if err := svc.Disconnect(ctx); err != nil {
		t.Fatal(err)
	}
	if got, err := svc.TokenForZone(ctx, FeatureDNS, "example.com"); !errors.Is(err, ErrNoAccountForZone) || got != "" {
		t.Fatalf("account %s served a zone it does not hold: %v", second.Name, err)
	}
}
