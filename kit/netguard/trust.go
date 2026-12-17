package netguard

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
)

// Trust anchor parse errors, so callers can return a precise 400.
var (
	ErrNoCertificates = errors.New("netguard: no PEM certificate found")
	ErrNotCA          = errors.New("netguard: certificate is not a CA certificate (basic constraints CA:TRUE and certificate signing are required)")
)

// systemBundlePaths are the usual system CA files, read to build a bundle file that tools outside Go can use.
var systemBundlePaths = []string{
	"/etc/ssl/certs/ca-certificates.crt",
	"/etc/pki/tls/certs/ca-bundle.crt",
	"/etc/ssl/ca-bundle.pem",
	"/etc/pki/tls/cacert.pem",
	"/etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem",
	"/etc/ssl/cert.pem",
}

// TrustStore holds the operator's extra root CAs merged with the system roots.
// Readers load one immutable snapshot, so a swap never races a handshake.
type TrustStore struct {
	mu     sync.Mutex
	state  atomic.Pointer[trustState]
	bundle atomic.Pointer[string]
	inject atomic.Pointer[func() bool]
}

type trustState struct {
	gen   uint64
	pool  *x509.CertPool
	pem   []byte
	count int
}

// DefaultTrust is the control plane's process wide store.
var DefaultTrust = NewTrustStore()

// NewTrustStore returns a store with no anchors, which means the system roots only.
func NewTrustStore() *TrustStore {
	t := &TrustStore{}
	t.state.Store(&trustState{})
	return t
}

// ParseCACerts parses every PEM certificate in b and refuses any that is not a CA certificate.
func ParseCACerts(b []byte) ([]*x509.Certificate, error) {
	var out []*x509.Certificate
	// A byte order mark hides the first BEGIN line from pem.Decode.
	rest := bytes.ReplaceAll(b, []byte("\ufeff"), nil)
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if block.Type == "TRUSTED CERTIFICATE" {
			return nil, errors.New("netguard: TRUSTED CERTIFICATE blocks are not accepted, convert with openssl x509 -in trusted.pem -out ca.pem")
		}
		if block.Type != "CERTIFICATE" {
			return nil, fmt.Errorf("netguard: unexpected PEM block %q, only CERTIFICATE is accepted", block.Type)
		}
		c, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("netguard: parse certificate: %w", err)
		}
		if !c.BasicConstraintsValid || !c.IsCA || (c.KeyUsage != 0 && c.KeyUsage&x509.KeyUsageCertSign == 0) {
			return nil, ErrNotCA
		}
		out = append(out, c)
	}
	if len(out) == 0 {
		return nil, ErrNoCertificates
	}
	return out, nil
}

// EncodeCerts renders certs as one PEM bundle.
func EncodeCerts(certs []*x509.Certificate) []byte {
	var buf bytes.Buffer
	for _, c := range certs {
		_ = pem.Encode(&buf, &pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})
	}
	return buf.Bytes()
}

// Set replaces the anchors with the CA certificates in bundle; empty clears them.
// A failure keeps the previous pool, so system roots are never dropped by a bad input.
func (t *TrustStore) Set(bundle []byte) (uint64, error) {
	var (
		certs []*x509.Certificate
		pool  *x509.CertPool
	)
	if len(bytes.TrimSpace(bundle)) > 0 {
		var err error
		if certs, err = ParseCACerts(bundle); err != nil {
			return t.Generation(), err
		}
		if pool, err = x509.SystemCertPool(); err != nil {
			return t.Generation(), fmt.Errorf("netguard: system roots unavailable, anchors not applied: %w", err)
		}
		for _, c := range certs {
			pool.AddCert(c)
		}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	next := &trustState{gen: t.state.Load().gen + 1, pool: pool, pem: EncodeCerts(certs), count: len(certs)}
	t.state.Store(next)
	return next.gen, nil
}

// Roots is the merged pool, or nil for the system default when no anchor is set.
func (t *TrustStore) Roots() *x509.CertPool { return t.state.Load().pool }

// Generation increases on every successful Set.
func (t *TrustStore) Generation() uint64 { return t.state.Load().gen }

// Count is the number of anchors in effect.
func (t *TrustStore) Count() int { return t.state.Load().count }

// PEM returns a copy of the anchors only, without the system roots.
func (t *TrustStore) PEM() []byte { return bytes.Clone(t.state.Load().pem) }

// SystemBundlePEM reads the first system CA file found, or nil when the platform keeps roots elsewhere.
func SystemBundlePEM() []byte {
	paths := systemBundlePaths
	if f := os.Getenv("SSL_CERT_FILE"); f != "" {
		paths = append([]string{f}, paths...)
	}
	return readFirst(paths)
}

func readFirst(paths []string) []byte {
	for _, p := range paths {
		if b, err := os.ReadFile(p); err == nil && len(bytes.TrimSpace(b)) > 0 { //nolint:gosec // fixed system CA paths
			return b
		}
	}
	return nil
}

// WriteBundle writes system roots plus anchors to path atomically and records it for BuildEnv.
// Without a readable system bundle nothing is written, since a file of anchors only would hide the system roots.
func (t *TrustStore) WriteBundle(path string) error {
	t.bundle.Store(nil)
	sys := SystemBundlePEM()
	if f := os.Getenv("SSL_CERT_FILE"); f != "" && filepath.Clean(f) == filepath.Clean(path) {
		sys = readFirst(systemBundlePaths)
	}
	if len(sys) == 0 {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // public CA certificates only
		return fmt.Errorf("netguard: create trust dir: %w", err)
	}
	var buf bytes.Buffer
	buf.Write(bytes.TrimSpace(sys))
	buf.WriteByte('\n')
	buf.Write(t.PEM())
	if err := writeFileAtomic(path, buf.Bytes()); err != nil {
		return fmt.Errorf("netguard: write trust bundle: %w", err)
	}
	t.bundle.Store(&path)
	return nil
}

func writeFileAtomic(path string, b []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".ca-bundle-*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(b)
	if err == nil {
		err = tmp.Chmod(0o644) //nolint:gosec // public CA certificates, read by build tools
	}
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// SetBuildGate decides live whether BuildEnv points build tools at the bundle file.
func (t *TrustStore) SetBuildGate(enabled func() bool) { t.inject.Store(&enabled) }

// BuildEnv returns SSL_CERT_FILE and GIT_SSL_CAINFO for child build processes, or nil when off, unset or missing.
func (t *TrustStore) BuildEnv() []string {
	p, g := t.bundle.Load(), t.inject.Load()
	if p == nil || *p == "" || g == nil || *g == nil || t.Count() == 0 || !(*g)() {
		return nil
	}
	if fi, err := os.Stat(*p); err != nil || fi.Size() == 0 {
		return nil
	}
	return []string{"SSL_CERT_FILE=" + *p, "GIT_SSL_CAINFO=" + *p}
}

// Transport wraps base so every new connection verifies against the current pool;
// a swap rebuilds the inner transport on the next request, with no restart.
func (t *TrustStore) Transport(base *http.Transport) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport.(*http.Transport) //nolint:forcetypeassert // the stdlib default is always *http.Transport
	}
	return &trustTransport{store: t, base: base}
}

// Wrap returns a copy of c whose transport follows the store; a non *http.Transport is left alone.
func (t *TrustStore) Wrap(c *http.Client) *http.Client {
	out := *c
	switch tr := c.Transport.(type) {
	case nil:
		out.Transport = t.Transport(nil)
	case *http.Transport:
		out.Transport = t.Transport(tr)
	}
	return &out
}

type trustTransport struct {
	store *TrustStore
	base  *http.Transport
	mu    sync.Mutex
	cur   atomic.Pointer[builtTransport]
}

type builtTransport struct {
	gen uint64
	rt  *http.Transport
}

func (t *trustTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return t.current().RoundTrip(r)
}

// CloseIdleConnections lets http.Client.CloseIdleConnections reach the inner transport.
func (t *trustTransport) CloseIdleConnections() {
	if b := t.cur.Load(); b != nil {
		b.rt.CloseIdleConnections()
	}
}

// Current is the inner transport for the pool in effect now; callers that clone per request,
// such as probes that add tls_skip_verify or an SNI override, start from it.
func (t *trustTransport) Current() *http.Transport { return t.current() }

func (t *trustTransport) current() *http.Transport {
	st := t.store.state.Load()
	if b := t.cur.Load(); b != nil && b.gen == st.gen {
		return b.rt
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	st = t.store.state.Load()
	old := t.cur.Load()
	if old != nil && old.gen == st.gen {
		return old.rt
	}
	next := t.base.Clone()
	// A caller that pinned its own RootCAs keeps them.
	if next.TLSClientConfig == nil || next.TLSClientConfig.RootCAs == nil {
		if st.pool != nil {
			if next.TLSClientConfig == nil {
				next.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
			}
			next.TLSClientConfig.RootCAs = st.pool
		}
	}
	t.cur.Store(&builtTransport{gen: st.gen, rt: next})
	if old != nil {
		old.rt.CloseIdleConnections()
	}
	return next
}
