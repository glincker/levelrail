package ingress

import (
	"context"
	"log/slog"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/store/storetest"
)

func previewGateRoutes(t *testing.T, basicAuth []store.DomainBasicAuth, required []string) int {
	t.Helper()
	desired := store.DesiredService{Name: "web-pr-3", Image: "img:v1", Port: 80, Domains: []string{"pr-3.example.com"}}
	rt := newFakeRuntime()
	rt.seedRunning(application.ContainerName(desired.Name, desired.Image, ""), 34567)
	st := &fakeStore{services: []store.DesiredService{desired}, basicAuth: basicAuth}
	resolver := &fakePasswordResolver{passwords: map[string]string{store.DomainBasicAuthSecretsKey("pr-3.example.com"): "pw"}}
	applier := &fakeApplier{}
	c := New(st, rt, applier, WithLogger(slog.New(slog.DiscardHandler)), WithDomainBasicAuthSecrets(resolver),
		WithPreviewGateRequired(func(context.Context) ([]string, error) { return required, nil }))
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	return len(applier.routes(t))
}

func TestPreviewGateGuard_GatedPreviewHostWithoutRowIsNotRouted(t *testing.T) {
	if n := previewGateRoutes(t, nil, []string{"web-pr-3"}); n != 0 {
		t.Fatalf("routes = %d, want none for a gated preview with no gate row", n)
	}
	if n := previewGateRoutes(t, []store.DomainBasicAuth{{Domain: "pr-3.example.com", Username: "preview"}}, []string{"web-pr-3"}); n != 1 {
		t.Fatalf("routes = %d, want the host routed once its gate row exists", n)
	}
	if n := previewGateRoutes(t, nil, nil); n != 1 {
		t.Fatalf("routes = %d, want an ungated preview policy to route as before", n)
	}
}

func TestPreviewGateSet_CoversOnlyListedServices(t *testing.T) {
	s := previewGateSet{"web-pr-3": true, "web-pr-3-api": true}
	for name, want := range map[string]bool{"web-pr-3": true, "web-pr-3-api": true, "web-pr-3-api-v2": false, "web-pr-3-worker": false, "shop-api-worker": false, "web-pr-31": false, "web": false} {
		if got := s.covers(name); got != want {
			t.Errorf("covers(%q) = %v, want %v", name, got, want)
		}
	}
}

// readyDB is a real store whose services all count as ready.
type readyDB struct{ *store.DB }

func (readyDB) GetConditionsForControllers(ctx context.Context, names []string) (map[string][]reconcile.Condition, error) {
	return (&fakeStore{}).GetConditionsForControllers(ctx, names)
}

// Previews deployed before the gate became the default have no gate row: a pass must gate and route them.
func TestPreviewGateGuard_MissingGatesAreCreatedOnce(t *testing.T) {
	ctx := context.Background()
	db := storetest.Open(t)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	mgr := secrets.NewManager(db, mk)
	rt := newFakeRuntime()
	for i, svc := range []store.DesiredService{
		{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"www.example.com"}},
		{Name: "web-pr-3", Image: "img:v1", Port: 80, Domains: []string{"pr-3.example.com"}},
		{Name: "web-pr-4", Image: "img:v1", Port: 80},
		{Name: "web-br-dev", Image: "img:v1", Port: 80, Domains: []string{"dev.example.com"}},
	} {
		if err := db.SaveDesiredService(ctx, svc); err != nil {
			t.Fatal(err)
		}
		rt.seedRunning(application.ContainerName(svc.Name, svc.Image, ""), 30000+i)
	}
	for n, name := range map[int]string{3: "web-pr-3", 4: "web-pr-4"} {
		if err := db.SavePreviewEnvironment(ctx, store.PreviewEnvironment{ID: name, AppName: "web", PRNumber: n, PreviewAppID: name, Status: store.PreviewStatusActive}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SaveBranchDeploy(ctx, store.BranchDeploy{ID: "b1", AppName: "web", Branch: "dev", Slug: "dev", DeployAppID: "web-br-dev", Status: "active"}); err != nil {
		t.Fatal(err)
	}
	required := WithPreviewGateRequired(func(context.Context) ([]string, error) {
		return []string{"web-pr-3", "web-pr-4", "web-br-dev"}, nil
	})
	// accounts reconciles once and returns each host's basic auth account, nil for an open host.
	accounts := func(opts ...Option) map[string]*ingress.BasicAuthAccount {
		t.Helper()
		applier := &fakeApplier{}
		opts = append(opts, required, WithLogger(slog.New(slog.DiscardHandler)), WithPublicHost("203.0.113.5"))
		if _, err := New(readyDB{db}, rt, applier, opts...).Reconcile(ctx); err != nil {
			t.Fatalf("Reconcile() error = %v", err)
		}
		out := map[string]*ingress.BasicAuthAccount{}
		for _, r := range applier.routes(t) {
			var acc *ingress.BasicAuthAccount
			for _, h := range r.Handle {
				if ba, ok := h.(ingress.BasicAuthHandler); ok {
					acc = &ba.Providers.HTTPBasic.Accounts[0]
				}
			}
			for _, m := range r.Match {
				for _, h := range m.Host {
					out[h] = acc
				}
			}
		}
		return out
	}

	// web has no access rule, so it also answers on its automatic address; no preview does.
	const auto = "web.203-0-113-5.sslip.io"
	if got := accounts(); len(got) != 2 || got["www.example.com"] != nil || got[auto] != nil {
		t.Fatalf("without secrets routed = %v, want only the production hosts, open", got)
	}

	fallback, ok := ingress.LoadFallbackResolver(ctx, db, "203.0.113.5").Domain("web-pr-4")
	if !ok {
		t.Fatal("no fallback host for web-pr-4")
	}
	var first string
	for pass := range 2 {
		got := accounts(WithDomainBasicAuthSecrets(mgr))
		if len(got) != 5 || got["www.example.com"] != nil || got[auto] != nil {
			t.Fatalf("pass %d: routed = %v, want 5 hosts with production open", pass, got)
		}
		password, err := mgr.Resolve(ctx, "preview-gate/web", "password")
		if err != nil || password == "" {
			t.Fatalf("pass %d: app password missing, err = %v", pass, err)
		}
		if first == "" {
			first = password
		}
		if password != first {
			t.Fatal("the second pass replaced the password")
		}
		for _, h := range []string{"pr-3.example.com", "dev.example.com", fallback} {
			acc := got[h]
			if acc == nil || acc.Username != store.DefaultPreviewGateUsername || bcrypt.CompareHashAndPassword([]byte(acc.Password), []byte(password)) != nil {
				t.Errorf("pass %d: %s is not behind the app's preview password", pass, h)
			}
		}
	}
	if marker, err := mgr.Resolve(ctx, "preview-gate/web", "generated"); err != nil || marker != "1" {
		t.Errorf("generated marker = %q, %v, want 1 so the password can be revealed", marker, err)
	}
	rows, err := db.ListDomainBasicAuth(ctx)
	if err != nil || len(rows) != 2 {
		t.Errorf("gate rows = %v, %v, want one per preview domain", rows, err)
	}
}

// operatorRaceSecrets starts an operator set right after the generator saw no password.
type operatorRaceSecrets struct {
	*secrets.Manager
	once sync.Once
	done chan error
}

func (s *operatorRaceSecrets) Exists(ctx context.Context, service, key string) (bool, error) {
	ok, err := s.Manager.Exists(ctx, service, key)
	s.once.Do(func() {
		wrote := make(chan struct{})
		go func() {
			defer close(wrote)
			defer store.LockPreviewGate()()
			err := s.SetValue(ctx, service, store.PreviewGateGeneratedEnvKey, "0")
			if err == nil {
				err = s.SetValue(ctx, service, store.PreviewGatePasswordEnvKey, "operator-pw")
			}
			s.done <- err
		}()
		// A locked generator keeps the operator waiting here; an unlocked one lets the write finish first.
		select {
		case <-wrote:
		case <-time.After(200 * time.Millisecond):
		}
	})
	return ok, err
}

func TestPreviewGateGuard_GenerationKeepsConcurrentOperatorPassword(t *testing.T) {
	ctx := context.Background()
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	sec := &operatorRaceSecrets{Manager: secrets.NewManager(storetest.Open(t), mk), done: make(chan error, 1)}
	if _, err := ensurePreviewPassword(ctx, sec, "web"); err != nil {
		t.Fatal(err)
	}
	if err := <-sec.done; err != nil {
		t.Fatal(err)
	}
	service := store.PreviewGateSecretsKey("web")
	if pw, err := sec.Resolve(ctx, service, store.PreviewGatePasswordEnvKey); err != nil || pw != "operator-pw" {
		t.Errorf("operator password was replaced, err = %v", err)
	}
	if marker, err := sec.Resolve(ctx, service, store.PreviewGateGeneratedEnvKey); err != nil || marker != "0" {
		t.Errorf("marker = %q, %v, want 0 so the operator password is not revealable", marker, err)
	}
}

func TestCreatePreviewGate_SkipsGateOffAndOwnedFallbackHost(t *testing.T) {
	ctx := context.Background()
	db := storetest.Open(t)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	sec := secrets.NewManager(db, mk)
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "shop", Image: "img:v1", Port: 80, Domains: []string{"owned.example.com"}}); err != nil {
		t.Fatal(err)
	}
	if user, err := createPreviewGate(ctx, db, sec, "web", "web-pr-3", "owned.example.com", true); err != nil || user != "" {
		t.Errorf("owned fallback host: user %q err %v, want skipped", user, err)
	}
	off := store.DefaultPreviewAppSettings("web")
	off.GateBasicAuth = false
	if err := db.SavePreviewAppSettings(ctx, off); err != nil {
		t.Fatal(err)
	}
	if user, err := createPreviewGate(ctx, db, sec, "web", "web-pr-3", "free.example.com", true); err != nil || user != "" {
		t.Errorf("gate off: user %q err %v, want skipped", user, err)
	}
	if ok, _ := sec.Exists(ctx, store.PreviewGateSecretsKey("web"), store.PreviewGatePasswordEnvKey); ok {
		t.Error("a skipped host still generated a password")
	}
}

func TestPreviewGateGuard_FallbackHostKeepsItsOwnPassword(t *testing.T) {
	c := New(&fakeStore{}, newFakeRuntime(), &fakeApplier{}, WithLogger(slog.New(slog.DiscardHandler)))
	own := store.DomainBasicAuth{Domain: "fallback.example.com", Username: "operator"}
	auth := map[string]store.DomainBasicAuth{own.Domain: own}
	c.ensurePreviewGates(context.Background(), previewGateSet{"web-pr-3": true},
		[]previewGateTarget{{name: "web-pr-3", fallback: true}}, auth,
		func(string) (string, bool) { return own.Domain, true })
	if auth[own.Domain] != own || len(c.previewFallbackGates) != 0 {
		t.Errorf("auth = %+v, fallback gates = %v, want the operator's gate untouched", auth, c.previewFallbackGates)
	}
}

func TestCreatePreviewGate_KeepsARowSetSinceThePassListedThem(t *testing.T) {
	ctx := context.Background()
	db := storetest.Open(t)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	sec := secrets.NewManager(db, mk)
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web-pr-3", Image: "img:v1", Port: 80, Domains: []string{"pr-3.example.com"}}); err != nil {
		t.Fatal(err)
	}
	key := store.DomainBasicAuthSecretsKey("pr-3.example.com")
	if err := sec.SetValue(ctx, key, store.DomainBasicAuthPasswordEnvKey, "operator-pw"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetDomainBasicAuth(ctx, "pr-3.example.com", "operator"); err != nil {
		t.Fatal(err)
	}
	user, err := createPreviewGate(ctx, db, sec, "web", "web-pr-3", "pr-3.example.com", false)
	if pw, rerr := sec.Resolve(ctx, key, store.DomainBasicAuthPasswordEnvKey); err != nil || rerr != nil || user != "operator" || pw != "operator-pw" {
		t.Errorf("user %q err %v, want the operator's gate untouched", user, err)
	}
}
