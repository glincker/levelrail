package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/netip"
	"os"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/authengine"
	"github.com/glincker/levelrail/internal/certflow"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// CertState is what the host knows about the certificate for the sslip.io
// name of its public address.
type CertState int

const (
	CertNone CertState = iota
	CertIssuing
	CertReady
)

// SetupLinkInput is everything chooseSetupLink needs, so the choice stays pure.
type SetupLinkInput struct {
	PublicIP      string
	IngressOwns   bool // Levelrail ingress holds ports 80 and 443
	Coexist       bool // another proxy owns 80 and 443
	Cert          CertState
	DashboardPort string
	SetupPath     string // "/login#setup=<token>" or empty

	// The rest matters only when ingress.ip_hosting is not off.
	IPHosting     string
	PublicIPCert  IPCertState
	LANIP         string
	LANCert       IPCertState
	CAFingerprint string
	CAPEM         string
}

// IPCertState is what the local listener serves for an IP address.
type IPCertState int

const (
	IPCertNone IPCertState = iota
	// IPCertOwnCA is signed by this server's internal CA, which browsers warn about.
	IPCertOwnCA
	IPCertTrusted
)

// SetupLink is the best dashboard URL plus why it is not HTTPS and the one
// command that fixes it.
type SetupLink struct {
	URL     string
	HTTPS   bool
	Reason  string
	Command string
	// CAPEM is the root to trust, shown on the server so it can travel over a channel the reader trusts.
	CAPEM string
}

// sslipName returns the dashed sslip.io host for a plain IPv4, or "".
func sslipName(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil || !a.Is4() {
		return ""
	}
	return strings.ReplaceAll(a.String(), ".", "-") + ".sslip.io"
}

func chooseSetupLink(in SetupLinkInput) SetupLink {
	if link, ok := ipSetupLink(in); ok {
		return link
	}
	name := sslipName(in.PublicIP)
	if name == "" {
		return SetupLink{
			URL:     "http://127.0.0.1:" + in.DashboardPort + in.SetupPath,
			Reason:  "no public IPv4 address was found, so there is no free HTTPS name for this server",
			Command: "ssh -L " + in.DashboardPort + ":127.0.0.1:" + in.DashboardPort + " <user>@<server-ip>",
		}
	}
	plain := "http://" + in.PublicIP + ":" + in.DashboardPort + in.SetupPath
	switch {
	case in.Coexist:
		return SetupLink{
			URL:     "http://127.0.0.1:" + in.DashboardPort + in.SetupPath,
			Reason:  "HTTPS was not issued because another proxy owns ports 80 and 443; terminate TLS there and point it at Levelrail ingress",
			Command: "ssh -L " + in.DashboardPort + ":127.0.0.1:" + in.DashboardPort + " <user>@" + in.PublicIP,
		}
	case in.Cert == CertReady:
		return SetupLink{URL: "https://" + name + in.SetupPath, HTTPS: true}
	case in.Cert == CertIssuing:
		return SetupLink{
			URL:     plain,
			Reason:  "the HTTPS certificate for " + name + " is still being issued",
			Command: "levelrail-cli settings ingress https status",
		}
	case !in.IngressOwns:
		return SetupLink{
			URL:     plain,
			Reason:  "ports 80 and 443 are not served by Levelrail ingress, so a certificate cannot be issued",
			Command: "sudo ufw allow 80,443/tcp && sudo systemctl restart levelrail",
		}
	}
	return SetupLink{
		URL:     plain,
		Reason:  "no HTTPS certificate exists yet for " + name,
		Command: "levelrail-cli settings ingress https enable --email you@example.com",
	}
}

// ipSetupLink picks an https link on an IP address when ip hosting serves one
// that beats the other choices. A trusted sslip.io name beats an own CA address.
func ipSetupLink(in SetupLinkInput) (SetupLink, bool) {
	public := in.IPHosting == runtimesettings.IPHostingPublic || in.IPHosting == runtimesettings.IPHostingBoth
	lan := in.IPHosting == runtimesettings.IPHostingLAN || in.IPHosting == runtimesettings.IPHostingBoth
	if in.Coexist || (!public && !lan) {
		return SetupLink{}, false
	}
	name := sslipName(in.PublicIP)
	if public && name != "" {
		switch {
		case in.PublicIPCert == IPCertTrusted:
			link := SetupLink{URL: "https://" + in.PublicIP + in.SetupPath, HTTPS: true}
			if in.Cert == CertReady {
				link.Reason = authengine.PasskeyIPReason + "; for passkeys open https://" + name
			}
			return link, true
		case in.PublicIPCert == IPCertOwnCA && in.Cert != CertReady:
			return ownCALink(in, in.PublicIP), true
		}
	}
	if lan && name == "" && in.LANIP != "" && in.LANCert != IPCertNone {
		return ownCALink(in, in.LANIP), true
	}
	return SetupLink{}, false
}

func ownCALink(in SetupLinkInput, ip string) SetupLink {
	reason := "the certificate for " + ip + " is signed by an authority this server made for its own addresses, so the browser warns until you trust its root; " +
		"the warning page cannot be used to check that root, so take it from this server over SSH instead: the copy printed below, or the command below run on the server"
	if in.CAFingerprint != "" {
		reason += " (SHA-256 " + in.CAFingerprint + ")"
	}
	return SetupLink{
		URL: "https://" + ip + in.SetupPath, HTTPS: true,
		Reason:  reason + "; " + authengine.PasskeyIPReason,
		Command: "levelrail-cli settings ingress ca --out ca.crt (on the server, after signing in), then copy ca.crt over SSH",
		CAPEM:   in.CAPEM,
	}
}

// withIPHosting fills the ip hosting fields from the server's reported state or
// the saved setting, and what the local listener serves. With the setting off, in is returned untouched.
func withIPHosting(ctx context.Context, db *store.DB, rs *runtimesettings.Service, in SetupLinkInput, addrs []ingress.InterfaceAddr) SetupLinkInput {
	// What the running server reports serving wins: this shell may lack its environment.
	state, serving, err := ingress.LoadIPHostingState(ctx, db)
	serving = serving && err == nil
	mode := rs.IPHosting(ctx)
	if serving {
		mode = state.Mode
	}
	if mode == runtimesettings.IPHostingOff {
		return in
	}
	in.IPHosting = mode
	root, err := ingress.LoadIPRootCA(ctx, db)
	var own *x509.CertPool
	if err == nil {
		own = x509.NewCertPool()
		own.AddCert(root.Certificate)
		in.CAFingerprint, in.CAPEM = root.Fingerprint, string(root.PEM)
	}
	port := portOf(os.Getenv("APP_INGRESS_HTTPS_ADDR"), "443")
	if sslipName(in.PublicIP) != "" {
		// Loopback works behind 1:1 NAT: the default server name selects the public certificate.
		in.PublicIPCert = probeIPCert(ctx, net.JoinHostPort("127.0.0.1", port), in.PublicIP, own)
	}
	lan := state.LANIPs
	if !serving {
		lan = ingress.LANAddresses(rs.List(ctx, runtimesettings.KeyIngressIPLANAddresses), addrs)
	}
	if len(lan) > 0 {
		in.LANIP = lan[0]
		in.LANCert = probeIPCert(ctx, net.JoinHostPort(in.LANIP, port), in.LANIP, own)
	}
	return in
}

// probeIPCert reports who signed the certificate served at dial for ip.
func probeIPCert(ctx context.Context, dial, ip string, own *x509.CertPool) IPCertState {
	verifies := func(roots *x509.CertPool) bool {
		pctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		d := tls.Dialer{Config: &tls.Config{ServerName: ip, RootCAs: roots, MinVersion: tls.VersionTLS12}}
		conn, err := d.DialContext(pctx, "tcp", dial)
		if err != nil {
			return false
		}
		_ = conn.Close()
		return true
	}
	// The own CA goes first: a machine that trusts it would otherwise report it as public.
	switch {
	case own != nil && verifies(own):
		return IPCertOwnCA
	case verifies(nil):
		return IPCertTrusted
	}
	return IPCertNone
}

// ingressOwnsWebPorts is true when the configured ingress addresses are the
// standard 80 and 443 (coexist mode moves them).
func ingressOwnsWebPorts() bool {
	return portOf(os.Getenv("APP_INGRESS_HTTP_ADDR"), "80") == "80" &&
		portOf(os.Getenv("APP_INGRESS_HTTPS_ADDR"), "443") == "443"
}

func portOf(addr, def string) string {
	if addr == "" {
		return def
	}
	if _, p, err := net.SplitHostPort(addr); err == nil && p != "" {
		return p
	}
	return def
}

// issuingFromLedger is true when domain has a recent started entry with no
// issued or failed entry after it.
func issuingFromLedger(rows []store.CertLedgerEntry, domain string, now time.Time, window time.Duration) bool {
	var started, done time.Time
	for _, r := range rows {
		if r.Domain != domain {
			continue
		}
		switch r.Kind {
		case certflow.KindStarted:
			if r.At.After(started) {
				started = r.At
			}
		case certflow.KindIssued, certflow.KindFailed:
			if r.At.After(done) {
				done = r.At
			}
		}
	}
	return !started.IsZero() && now.Sub(started) <= window && !done.After(started)
}

// probeCertState checks the local listener for a certificate that browsers
// would accept for name, then the stored ledger for a pending issuance.
func probeCertState(ctx context.Context, db *store.DB, name string) CertState {
	if name == "" {
		return CertNone
	}
	pctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	d := tls.Dialer{Config: &tls.Config{ServerName: name, MinVersion: tls.VersionTLS12}}
	if conn, err := d.DialContext(pctx, "tcp", net.JoinHostPort("127.0.0.1", portOf(os.Getenv("APP_INGRESS_HTTPS_ADDR"), "443"))); err == nil {
		_ = conn.Close()
		return CertReady
	}
	now := time.Now()
	window := time.Duration(clampMinutes(runtimesettings.New(db, os.LookupEnv).Int(ctx, runtimesettings.KeySetupHTTPSIssuingWindow))) * time.Minute
	if rows, err := db.LoadCertLedger(ctx, now, certflow.LedgerKeep); err == nil && issuingFromLedger(rows, name, now, window) {
		return CertIssuing
	}
	return CertNone
}

func clampMinutes(n int) int { return min(max(n, 1), 240) }
