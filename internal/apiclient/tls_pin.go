package apiclient

import (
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

type tlsPin struct {
	fingerprint string
	transport   *http.Transport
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
func RegisterTLSPin(apiURL, fingerprint string) { registerTLSPin(apiURL, fingerprint) }

// registerTLSPin makes every request to apiURL's host accept only the pinned certificate.
// A malformed fingerprint still registers, so it fails closed.
func registerTLSPin(apiURL, fingerprint string) {
	fingerprint = tlspin.Normalize(fingerprint)
	u, err := url.Parse(apiURL)
	if fingerprint == "" || err != nil || u.Hostname() == "" {
		return
	}
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.TLSClientConfig = tlspin.Config(fingerprint)
	tlsPins.mu.Lock()
	defer tlsPins.mu.Unlock()
	if tlsPins.byHost[tlsPinHost(u)].fingerprint != fingerprint {
		tlsPins.byHost[tlsPinHost(u)] = tlsPin{fingerprint: fingerprint, transport: t}
	}
}

func tlsPinFor(u *url.URL) (tlsPin, bool) {
	tlsPins.mu.Lock()
	defer tlsPins.mu.Unlock()
	p, ok := tlsPins.byHost[tlsPinHost(u)]
	return p, ok
}

func savedTLSPin(apiURL string) string {
	u, err := url.Parse(apiURL)
	if err != nil || u.Hostname() == "" {
		return ""
	}
	p, _ := tlsPinFor(u)
	return p.fingerprint
}

func (p tlsPin) roundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "https" {
		return nil, errors.New("a certificate fingerprint is set for this server, so only https is allowed")
	}
	return p.transport.RoundTrip(req)
}
