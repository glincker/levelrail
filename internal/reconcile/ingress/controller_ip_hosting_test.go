package ingress

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"log/slog"
	"math/big"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/store"
)

func reconcileWithIPHosting(t *testing.T, opts ...Option) (*ingress.Config, string) {
	t.Helper()
	st := &fakeStore{settings: store.IngressSettings{PrimaryDomain: "dash.levelrail.dev", ACMEEnabled: true, ACMEEmail: "ops@levelrail.dev"}}
	applier := &fakeApplier{}
	base := []Option{WithLogger(slog.New(slog.DiscardHandler)), WithDashboardDial("127.0.0.1:8080"), WithPublicHost("203.0.113.7"), WithCertStore(ipTestStore(t))}
	if _, err := New(st, newFakeRuntime(), applier, append(base, opts...)...).Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	raw, err := json.Marshal(applier.lastCfg)
	if err != nil {
		t.Fatal(err)
	}
	return applier.lastCfg, string(raw)
}

func ipMode(mode string) Option {
	return WithIPHosting(
		func(context.Context) IPHostingSettings {
			return IPHostingSettings{Mode: mode, Profile: "shortlived", LANAddresses: []string{"auto"}}
		},
		func() ([]ingress.InterfaceAddr, error) {
			return []ingress.InterfaceAddr{{Interface: "ens3", IP: net.ParseIP("10.0.0.5")}}, nil
		})
}

func TestReconcileIPHostingOffLeavesConfigIdentical(t *testing.T) {
	_, want := reconcileWithIPHosting(t)
	_, got := reconcileWithIPHosting(t, ipMode("off"))
	if got != want {
		t.Fatalf("ip hosting off changed the config:\n%s\n%s", got, want)
	}
	for _, s := range []string{"203.0.113.7", "10.0.0.5", "tls_connection_policies", "profile"} {
		if strings.Contains(want, s) {
			t.Errorf("config without ip hosting mentions %q", s)
		}
	}
}

func TestReconcileIPHostingPublic(t *testing.T) {
	cfg, raw := reconcileWithIPHosting(t, ipMode("public"))
	first := cfg.Apps.TLS.Automation.Policies[0]
	if !slices.Equal(first.Subjects, []string{"203.0.113.7"}) {
		t.Fatalf("first policy subjects = %v", first.Subjects)
	}
	if !strings.Contains(raw, `"profile":"shortlived"`) || !strings.Contains(raw, `"default_sni":"203.0.113.7"`) {
		t.Fatalf("config lacks profile or default sni: %s", raw)
	}
	if strings.Contains(raw, "10.0.0.5") {
		t.Fatalf("public mode must not serve the LAN address: %s", raw)
	}
}

func TestReconcileIPHostingBothAndCarrierNAT(t *testing.T) {
	_, raw := reconcileWithIPHosting(t, ipMode("both"))
	if !strings.Contains(raw, `"subjects":["10.0.0.5"],"issuers":[{"module":"internal","ca":"levelrail-ip-`) ||
		!strings.Contains(raw, `"host":["10.0.0.5"],"remote_ip":{"ranges":["10.0.0.0/8",`) {
		t.Fatalf("LAN policy missing: %s", raw)
	}
	_, raw = reconcileWithIPHosting(t, ipMode("public"), WithPublicHost("100.64.3.4"))
	if strings.Contains(raw, "100.64.3.4") || strings.Contains(raw, "tls_connection_policies") {
		t.Fatalf("carrier grade NAT must not be certified: %s", raw)
	}
}

func ipTestStore(t *testing.T) *store.DB {
	t.Helper()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func saveIPLeaf(t *testing.T, db *store.DB, ip string, notBefore, notAfter time.Time) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: notBefore, NotAfter: notAfter}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	value := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := db.SaveCertStorageValue(context.Background(), "certificates/acme.test-directory/"+ip+"/"+ip+".crt", value); err != nil {
		t.Fatal(err)
	}
}

func TestAlertExpiringIPCerts(t *testing.T) {
	now := time.Now()
	const ip = "203.0.113.7"
	const lifetime = 160 * time.Hour
	db := ipTestStore(t)
	c := New(&fakeStore{}, newFakeRuntime(), &fakeApplier{}, WithLogger(slog.New(slog.DiscardHandler)), WithCertStore(db), ipMode("public"))
	plan := &ingress.IPHosting{PublicIPs: []string{ip}}
	served := map[string]string{ip: dashboardRouteOwner}
	failures := ingress.DefaultACMEFailures()
	t.Cleanup(func() { failures.Clear(ip) })
	check := func(left, lead time.Duration, want bool, why string) {
		t.Helper()
		saveIPLeaf(t, db, ip, now.Add(left-lifetime), now.Add(left))
		c.alertExpiringIPCerts(context.Background(), plan, lead, served, now)
		if _, failing := failures.Get(ip); failing != want {
			t.Fatalf("%s: failing = %v, want %v", why, failing, want)
		}
	}
	check(52*time.Hour, 144*time.Hour, false, "a large lead must not fire before normal renewal is overdue")
	check(40*time.Hour, 10*time.Hour, false, "outside the configured lead")
	check(40*time.Hour, 48*time.Hour, true, "overdue and inside the lead")
	check(lifetime, 48*time.Hour, false, "renewal clears the record")

	check(20*time.Hour, 48*time.Hour, true, "overdue again")
	c.alertExpiringIPCerts(context.Background(), nil, 0, map[string]string{}, now)
	if _, failing := failures.Get(ip); failing {
		t.Fatal("a dropped address keeps its record")
	}
}

func TestReconcileIPHostingOffRemovesState(t *testing.T) {
	db := ipTestStore(t)
	reconcileWithIPHosting(t, WithCertStore(db), ipMode("lan"))
	if st, ok, err := ingress.LoadIPHostingState(context.Background(), db); err != nil || !ok || st.Mode != "lan" {
		t.Fatalf("state = %+v %v %v", st, ok, err)
	}
	reconcileWithIPHosting(t, WithCertStore(db), ipMode("off"))
	if _, ok, err := ingress.LoadIPHostingState(context.Background(), db); err != nil || ok {
		t.Fatalf("state kept when off: %v %v", ok, err)
	}
}
