package main

import (
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/certflow"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestChooseSetupLink(t *testing.T) {
	base := SetupLinkInput{PublicIP: "203.0.113.7", IngressOwns: true, DashboardPort: "8080", SetupPath: "/login#setup=tok"}
	cases := []struct {
		name      string
		mod       func(*SetupLinkInput)
		wantURL   string
		wantHTTPS bool
		wantInfo  string
	}{
		{"cert ready", func(i *SetupLinkInput) { i.Cert = CertReady }, "https://203-0-113-7.sslip.io/login#setup=tok", true, ""},
		{"issuing", func(i *SetupLinkInput) { i.Cert = CertIssuing }, "http://203.0.113.7:8080/login#setup=tok", false, "still being issued"},
		{"ports not ours", func(i *SetupLinkInput) { i.IngressOwns = false }, "http://203.0.113.7:8080/login#setup=tok", false, "ufw allow 80,443"},
		{"coexist", func(i *SetupLinkInput) { i.Coexist = true; i.IngressOwns = false }, "http://127.0.0.1:8080/login#setup=tok", false, "another proxy owns ports 80 and 443"},
		{"no public ip", func(i *SetupLinkInput) { i.PublicIP = "" }, "http://127.0.0.1:8080/login#setup=tok", false, "no public IPv4"},
		{"no cert yet", func(*SetupLinkInput) {}, "http://203.0.113.7:8080/login#setup=tok", false, "https enable"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := base
			c.mod(&in)
			got := chooseSetupLink(in)
			if got.URL != c.wantURL || got.HTTPS != c.wantHTTPS {
				t.Fatalf("got %q https=%v, want %q https=%v", got.URL, got.HTTPS, c.wantURL, c.wantHTTPS)
			}
			if c.wantInfo != "" && !strings.Contains(got.Reason+" "+got.Command, c.wantInfo) {
				t.Fatalf("reason/command %q %q lack %q", got.Reason, got.Command, c.wantInfo)
			}
			if c.wantHTTPS && (got.Reason != "" || got.Command != "") {
				t.Fatalf("https link carries a reason: %+v", got)
			}
		})
	}
}

func TestIssuingFromLedger(t *testing.T) {
	now := time.Now()
	row := func(kind string, ago time.Duration) store.CertLedgerEntry {
		return store.CertLedgerEntry{Domain: "d", Kind: kind, At: now.Add(-ago)}
	}
	w := 15 * time.Minute
	if !issuingFromLedger([]store.CertLedgerEntry{row(certflow.KindStarted, time.Minute)}, "d", now, w) {
		t.Fatal("recent start should be issuing")
	}
	if issuingFromLedger([]store.CertLedgerEntry{row(certflow.KindStarted, time.Minute), row(certflow.KindIssued, 0)}, "d", now, w) {
		t.Fatal("issued after start is not issuing")
	}
	if issuingFromLedger([]store.CertLedgerEntry{row(certflow.KindStarted, time.Hour)}, "d", now, w) {
		t.Fatal("stale start is not issuing")
	}
}

func TestChooseSetupLinkIPCert(t *testing.T) {
	base := SetupLinkInput{PublicIP: "203.0.113.7", IngressOwns: true, DashboardPort: "8080", SetupPath: "/login#setup=tok", CAFingerprint: "AB:CD"}
	const ipURL, sslipURL = "https://203.0.113.7/login#setup=tok", "https://203-0-113-7.sslip.io/login#setup=tok"
	cases := []struct {
		name     string
		mod      func(*SetupLinkInput)
		wantURL  string
		wantInfo string
	}{
		{"trusted ip cert", func(i *SetupLinkInput) { i.IPHosting, i.PublicIPCert = "public", IPCertTrusted }, ipURL, ""},
		{"trusted ip keeps sslip for passkeys", func(i *SetupLinkInput) { i.IPHosting, i.PublicIPCert, i.Cert = "both", IPCertTrusted, CertReady }, ipURL, "for passkeys open https://203-0-113-7.sslip.io"},
		{"own CA beats plain http", func(i *SetupLinkInput) { i.IPHosting, i.PublicIPCert = "public", IPCertOwnCA }, ipURL, "SHA-256 AB:CD"},
		{"own CA root travels over ssh", func(i *SetupLinkInput) { i.IPHosting, i.PublicIPCert = "public", IPCertOwnCA }, ipURL, "warning page cannot be used to check that root"},
		{"trusted sslip beats own CA", func(i *SetupLinkInput) { i.IPHosting, i.PublicIPCert, i.Cert = "public", IPCertOwnCA, CertReady }, sslipURL, ""},
		{"lan only host", func(i *SetupLinkInput) {
			i.PublicIP, i.IPHosting, i.LANIP, i.LANCert = "", "lan", "192.168.1.5", IPCertOwnCA
		}, "https://192.168.1.5/login#setup=tok", "settings ingress ca"},
		{"nothing served yet", func(i *SetupLinkInput) { i.IPHosting = "public" }, "http://203.0.113.7:8080/login#setup=tok", "https enable"},
		{"coexist", func(i *SetupLinkInput) { i.IPHosting, i.PublicIPCert, i.Coexist = "public", IPCertTrusted, true }, "http://127.0.0.1:8080/login#setup=tok", "another proxy"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := base
			c.mod(&in)
			got := chooseSetupLink(in)
			if got.URL != c.wantURL || !strings.Contains(got.Reason+" "+got.Command, c.wantInfo) {
				t.Fatalf("got %q (%q %q), want %q with %q", got.URL, got.Reason, got.Command, c.wantURL, c.wantInfo)
			}
		})
	}
}

func TestChooseSetupLinkIPHostingOffUnchanged(t *testing.T) {
	for _, publicIP := range []string{"203.0.113.7", ""} {
		for _, cert := range []CertState{CertNone, CertIssuing, CertReady} {
			plain := SetupLinkInput{PublicIP: publicIP, IngressOwns: true, DashboardPort: "8080", Cert: cert}
			off := plain
			off.IPHosting, off.PublicIPCert, off.LANIP, off.LANCert = "off", IPCertTrusted, "192.168.1.5", IPCertOwnCA
			if got, want := chooseSetupLink(off), chooseSetupLink(plain); got != want {
				t.Fatalf("ip hosting off changed the link: %+v, want %+v", got, want)
			}
		}
	}
}

func TestProbeIPCert(t *testing.T) {
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	own := x509.NewCertPool()
	own.AddCert(srv.Certificate())
	addr := srv.Listener.Addr().String()
	if got := probeIPCert(t.Context(), addr, "127.0.0.1", own); got != IPCertOwnCA {
		t.Errorf("own CA = %v", got)
	}
	if got := probeIPCert(t.Context(), addr, "127.0.0.1", nil); got != IPCertNone {
		t.Errorf("unknown CA = %v", got)
	}
}

func TestWithIPHostingUsesServerState(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	rs := runtimesettings.New(db, func(string) (string, bool) { return "", false })
	in := SetupLinkInput{}
	if got := withIPHosting(ctx, db, rs, in, nil); got != in {
		t.Fatalf("off must leave the input alone: %+v", got)
	}
	// The server runs with ip hosting on through an environment this shell lacks.
	id, err := ingress.EnsureIPCA(ctx, db, []string{"192.168.1.5"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := ingress.SaveIPHostingState(ctx, db, &ingress.IPHostingState{Mode: "lan", CAID: id, LANIPs: []string{"192.168.1.5"}}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("APP_INGRESS_HTTPS_ADDR", "127.0.0.1:1")
	got := withIPHosting(ctx, db, rs, in, nil)
	if got.IPHosting != "lan" || got.LANIP != "192.168.1.5" || got.CAFingerprint == "" || !strings.Contains(got.CAPEM, "BEGIN CERTIFICATE") {
		t.Fatalf("server state ignored: %+v", got)
	}
}
