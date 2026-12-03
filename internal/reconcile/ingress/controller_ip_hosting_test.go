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
	base := []Option{WithLogger(slog.New(slog.DiscardHandler)), WithDashboardDial("127.0.0.1:8080"), WithPublicHost("203.0.113.7")}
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
	if !strings.Contains(raw, `"subjects":["10.0.0.5"],"issuers":[{"module":"internal"}]`) {
		t.Fatalf("LAN policy missing: %s", raw)
	}
	_, raw = reconcileWithIPHosting(t, ipMode("public"), WithPublicHost("100.64.3.4"))
	if strings.Contains(raw, "100.64.3.4") || strings.Contains(raw, "tls_connection_policies") {
		t.Fatalf("carrier grade NAT must not be certified: %s", raw)
	}
}

type expiringCertStore struct {
	fakeCertStore
	pem []byte
}

func (s expiringCertStore) ListCertStorageKeys(context.Context, string, bool) ([]string, error) {
	return []string{"certificates/acme.test-directory/203.0.113.7/203.0.113.7.crt"}, nil
}

func (s expiringCertStore) GetCertStorageValue(context.Context, string) (*store.CertStorageValue, error) {
	return &store.CertStorageValue{Value: s.pem}, nil
}

func TestAlertExpiringIPCerts(t *testing.T) {
	now := time.Now()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: now.Add(-time.Hour), NotAfter: now.Add(20 * time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	c := &Controller{certStore: expiringCertStore{pem: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})}}
	plan := &ingress.IPHosting{PublicIPs: []string{"203.0.113.7"}}
	t.Cleanup(func() { ingress.DefaultACMEFailures().Clear("203.0.113.7") })

	c.alertExpiringIPCerts(context.Background(), plan, 10*time.Hour, now)
	if _, failing := ingress.DefaultACMEFailures().Get("203.0.113.7"); failing {
		t.Fatal("alerted outside the lead time")
	}
	c.alertExpiringIPCerts(context.Background(), plan, 48*time.Hour, now)
	if f, failing := ingress.DefaultACMEFailures().Get("203.0.113.7"); !failing || !f.Renewal {
		t.Fatalf("no renewal failure recorded: %+v %v", f, failing)
	}
}
