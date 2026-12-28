package apiclient

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"

	"github.com/glincker/levelrail/internal/tlspin"
)

// EnvTLSFingerprint is the env var and credentials key naming the SHA-256 fingerprint of a
// server certificate that no public authority signed.
const EnvTLSFingerprint = "APP_TLS_FINGERPRINT"

// tlsPin trusts one certificate by fingerprint, or every certificate for the host that root signed.
type tlsPin struct {
	fingerprint, root string
	// confirmed marks what the person confirmed in this process, which a value from the file never replaces.
	confirmed bool
	transport *http.Transport
}

var tlsPins = struct {
	mu     sync.Mutex
	byHost map[string]tlsPin
}{byHost: map[string]tlsPin{}}

func tlsPinHost(u *url.URL) string {
	// ref: d539f6473a21
	port := u.Port()
	if port == "" {
		port = "443"
		if u.Scheme == "http" {
			port = "80"
		}
	}
	return net.JoinHostPort(strings.ToLower(u.Hostname()), port)
}

// RegisterEnvTLSPin applies APP_TLS_FINGERPRINT to apiURL, for clients built outside NewClient.
func RegisterEnvTLSPin(apiURL string) { registerTLSPin(apiURL, os.Getenv(EnvTLSFingerprint)) }

// RegisterTLSPin makes requests to apiURL's host accept only the certificate with this fingerprint.
// It holds for the rest of the process, over whatever the credentials file still says.
func RegisterTLSPin(apiURL, fingerprint string) {
	setTLSPin(apiURL, tlsPin{fingerprint: tlspin.Normalize(fingerprint), confirmed: true})
}

// registerTLSPin makes every request to apiURL's host accept only the pinned certificate.
// A malformed fingerprint still registers, so it fails closed.
func registerTLSPin(apiURL, fingerprint string) {
	setTLSPin(apiURL, tlsPin{fingerprint: tlspin.Normalize(fingerprint)})
}

// registerTLSRoot makes requests to apiURL's host accept only certificates root signed for it, so a
// renewed one still works. root is base64 DER; a malformed one still registers, so it fails closed.
func registerTLSRoot(apiURL, root string) {
	setTLSPin(apiURL, tlsPin{root: root})
}

func setTLSPin(apiURL string, p tlsPin) {
	u, err := url.Parse(apiURL)
	if p.fingerprint == "" && p.root == "" || err != nil || u.Hostname() == "" {
		return
	}
	p.transport = http.DefaultTransport.(*http.Transport).Clone()
	if p.root != "" {
		p.transport.TLSClientConfig = &tls.Config{RootCAs: tlsRootPool(p.root), MinVersion: tls.VersionTLS12}
	} else {
		p.transport.TLSClientConfig = tlspin.Config(p.fingerprint)
	}
	tlsPins.mu.Lock()
	defer tlsPins.mu.Unlock()
	old := tlsPins.byHost[tlsPinHost(u)]
	same := old.fingerprint == p.fingerprint && old.root == p.root
	if p.confirmed || !old.confirmed && !same {
		tlsPins.byHost[tlsPinHost(u)] = p
	}
}

func tlsRootPool(root string) *x509.CertPool {
	pool := x509.NewCertPool()
	der, err := base64.StdEncoding.DecodeString(root)
	if err != nil {
		return pool
	}
	if cert, err := x509.ParseCertificate(der); err == nil {
		pool.AddCert(cert)
	}
	return pool
}

func tlsPinFor(u *url.URL) (tlsPin, bool) {
	tlsPins.mu.Lock()
	defer tlsPins.mu.Unlock()
	p, ok := tlsPins.byHost[tlsPinHost(u)]
	return p, ok
}

func savedTLSPin(apiURL string) (fingerprint, root string) {
	u, err := url.Parse(apiURL)
	if err != nil || u.Hostname() == "" {
		return "", ""
	}
	p, _ := tlsPinFor(u)
	return p.fingerprint, p.root
}

// pinChangedError leaves the new fingerprint out: printed here it would be copied, not compared.
type pinChangedError struct{ err error }

func (e pinChangedError) Error() string {
	return "the server presented a certificate other than the pinned one. Internal certificates renew often: compare the fingerprint in the dashboard, then connect again"
}

func (e pinChangedError) Unwrap() error { return e.err }

func (p tlsPin) roundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "https" {
		return nil, errors.New("a certificate fingerprint is set for this server, so only https is allowed")
	}
	res, err := p.transport.RoundTrip(req)
	var changed *tlspin.UntrustedError
	if errors.As(err, &changed) {
		return nil, pinChangedError{err}
	}
	return res, err
}
