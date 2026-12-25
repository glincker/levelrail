package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/certflow"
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
		{"private bind", func(i *SetupLinkInput) { i.ListenHost, i.Cert = "192.168.1.20", CertReady }, "http://192.168.1.20:8080/login#setup=tok", false, ""},
		{"public bind", func(i *SetupLinkInput) { i.ListenHost = "203.0.113.9" }, "http://203.0.113.9:8080/login#setup=tok", false, ""},
		{"hostname bind", func(i *SetupLinkInput) { i.ListenHost = "nas.local" }, "http://nas.local:8080/login#setup=tok", false, ""},
		{"loopback bind", func(i *SetupLinkInput) { i.ListenHost = "127.0.0.1" }, "http://127.0.0.1:8080/login#setup=tok", false, "ssh -L"},
		{"container, address unknown", func(i *SetupLinkInput) { i.ListenHost, i.LANHost = "0.0.0.0", serverAddressPlaceholder }, "http://<server-address>:8080/login#setup=tok", false, ""},
		{"configured dashboard wins", func(i *SetupLinkInput) { i.Dashboard, i.ListenHost = "https://panel.example.com", "192.168.1.20" }, "https://panel.example.com/login#setup=tok", true, ""},
		{"configured domain not ready", func(i *SetupLinkInput) { i.PendingDomain = "panel.example.com" }, "http://203.0.113.7:8080/login#setup=tok", false, "panel.example.com has no trusted"},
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

func TestConfiguredDashboard(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	t.Setenv("APP_INGRESS_HTTPS_ADDR", "127.0.0.1:1")
	check := func(wantOrigin, wantPending string) {
		t.Helper()
		if origin, pending := configuredDashboard(ctx, db); origin != wantOrigin || pending != wantPending {
			t.Fatalf("got %q, %q, want %q, %q", origin, pending, wantOrigin, wantPending)
		}
	}
	check("", "")
	settings := store.IngressSettings{PrimaryDomain: "panel.example.com"}
	if err := db.UpdateIngressSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	check("", "panel.example.com")
	settings.TLSTerminatedUpstream, settings.PublicHTTPSPort = true, 8443
	if err := db.UpdateIngressSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	check("https://panel.example.com:8443", "")
	if err := db.SetDashboardURL(ctx, "https://dash.example.com"); err != nil {
		t.Fatal(err)
	}
	check("https://dash.example.com", "")
}
