package k8sconn

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/secretmask"
)

const (
	// gkeTokenURI is the only token endpoint a key may name, so a crafted key cannot aim the
	// signed assertion at another host.
	gkeTokenURI = "https://oauth2.googleapis.com/token" //nolint:gosec // public endpoint, not a credential
	// cloud-platform is the scope GKE accepts for API server access; a narrower one is unverified.
	gkeScope       = "https://www.googleapis.com/auth/cloud-platform"
	gkeGrantType   = "urn:ietf:params:oauth:grant-type:jwt-bearer"
	gkeAssertTTL   = time.Hour
	gkeClockSkew   = 30 * time.Second
	gkeMaxTokenTTL = time.Hour
	gkeMaxRSABits  = 4096
	gkeCacheMargin = 60 * time.Second
	gkeKeyMaxLen   = 16 << 10
)

// gkeEndpoint is a test seam only; production code always uses gkeTokenURI.
var gkeEndpoint = gkeTokenURI

// GKECredentials is the service account identity Levelrail mints GKE tokens with.
type GKECredentials struct {
	ClientEmail string
	PrivateKey  string
	KeyID       string
}

type gkeKeyFile struct {
	Type         string `json:"type,omitempty"`
	ClientEmail  string `json:"client_email"`
	PrivateKey   string `json:"private_key"`
	PrivateKeyID string `json:"private_key_id,omitempty"`
	TokenURI     string `json:"token_uri"`
}

// ParseGKEKey reads a service account key file. Errors never repeat a value.
func ParseGKEKey(raw string) (GKECredentials, error) {
	if raw == "" || len(raw) > gkeKeyMaxLen {
		return GKECredentials{}, errors.New("k8sconn: gcp service account key is missing or too large")
	}
	var f gkeKeyFile
	if err := json.Unmarshal([]byte(raw), &f); err != nil {
		return GKECredentials{}, errors.New("k8sconn: gcp service account key is not valid json")
	}
	c := GKECredentials{ClientEmail: f.ClientEmail, PrivateKey: f.PrivateKey, KeyID: f.PrivateKeyID}
	if f.Type != "" && f.Type != "service_account" {
		return GKECredentials{}, errors.New("k8sconn: gcp key must be a service account key")
	}
	if f.TokenURI != gkeTokenURI {
		return GKECredentials{}, errors.New("k8sconn: gcp key token_uri must be " + gkeTokenURI)
	}
	if err := c.Validate(); err != nil {
		return GKECredentials{}, err
	}
	return c, nil
}

// Validate checks shapes and that the private key is a usable RSA key.
func (c GKECredentials) Validate() error {
	at := strings.Index(c.ClientEmail, "@")
	if at < 1 || at == len(c.ClientEmail)-1 || len(c.ClientEmail) > 254 || strings.ContainsAny(c.ClientEmail, " \r\n\t\"") {
		return errors.New("k8sconn: gcp client_email is not valid")
	}
	if len(c.KeyID) > 128 || strings.ContainsAny(c.KeyID, " \r\n\t\"") {
		return errors.New("k8sconn: gcp private_key_id is not valid")
	}
	if _, err := c.rsaKey(); err != nil {
		return err
	}
	return nil
}

var (
	gkeRSAMu    sync.Mutex
	gkeRSAKeys  = map[string]*rsa.PrivateKey{}
	gkeRSAKeyMx = 64
)

// rsaKey parses the private key once per distinct key; the cache is small and bounded.
func (c GKECredentials) rsaKey() (*rsa.PrivateKey, error) {
	sum := sha256.Sum256([]byte(c.PrivateKey))
	ck := hex.EncodeToString(sum[:])
	gkeRSAMu.Lock()
	rk, ok := gkeRSAKeys[ck]
	gkeRSAMu.Unlock()
	if ok {
		return rk, nil
	}
	block, _ := pem.Decode([]byte(c.PrivateKey))
	if block == nil {
		return nil, errors.New("k8sconn: gcp private_key is not pem")
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, errors.New("k8sconn: gcp private_key is not a pkcs8 key")
	}
	rk, ok = k.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("k8sconn: gcp private_key is not an rsa key")
	}
	if rk.N.BitLen() > gkeMaxRSABits {
		return nil, errors.New("k8sconn: gcp private_key is larger than 4096 bits")
	}
	gkeRSAMu.Lock()
	if len(gkeRSAKeys) >= gkeRSAKeyMx {
		clear(gkeRSAKeys)
	}
	gkeRSAKeys[ck] = rk
	gkeRSAMu.Unlock()
	return rk, nil
}

// KeyJSON is the minimal key file that gets stored sealed; unrelated fields are dropped.
func (c GKECredentials) KeyJSON() (string, error) {
	b, err := json.Marshal(gkeKeyFile{ //nolint:gosec // the key is stored sealed, never returned
		Type: "service_account", ClientEmail: c.ClientEmail, PrivateKey: c.PrivateKey,
		PrivateKeyID: c.KeyID, TokenURI: gkeTokenURI,
	})
	return string(b), err
}

// MaskSecrets registers the private key so it never reaches a log line.
func (c GKECredentials) MaskSecrets() { secretmask.Add(c.PrivateKey) }

// GKEHostAllowed reports whether a server URL is a GKE endpoint (.gke.goog) or a raw IP,
// which GKE public endpoints often are. Other names need k8s.gke_any_server_host.
func GKEHostAllowed(server string) bool {
	u, err := ParseServer(server)
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return strings.HasSuffix(h, ".gke.goog") || net.ParseIP(h) != nil
}

func gkeCacheKey(c GKECredentials) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{c.ClientEmail, c.KeyID, c.PrivateKey}, "\x00")))
	return hex.EncodeToString(sum[:])
}

type cachedGKEToken struct {
	token string
	until time.Time
}

type gkeCall struct {
	done  chan struct{}
	token string
	err   error
}

// GKEFailureBackoff is how long a failed mint blocks new attempts for the same identity,
// so a failing endpoint is not hit by every request.
const GKEFailureBackoff = 5 * time.Second

var (
	gkeCacheMu sync.Mutex
	gkeCache   = map[string]cachedGKEToken{}
	gkeFlight  = map[string]*gkeCall{}
	gkeFailed  = map[string]time.Time{}
	// gkeGen bumps on forget, so a mint that was in flight cannot re-cache a disconnected identity.
	gkeGen = map[string]uint64{}
)

// GKEForget drops one identity's cached token, for disconnect.
func GKEForget(c GKECredentials) {
	key := gkeCacheKey(c)
	gkeCacheMu.Lock()
	defer gkeCacheMu.Unlock()
	delete(gkeCache, key)
	delete(gkeFailed, key)
	gkeGen[key]++
}

// GKETokenCached reuses an access token until 60s before it expires. The key is a hash of
// the whole identity, so a rotated key never serves a stale token. Concurrent callers for one
// identity share a single mint.
func GKETokenCached(ctx context.Context, c GKECredentials, now time.Time, timeout time.Duration, maxBody int64) (string, error) {
	key := gkeCacheKey(c)
	gkeCacheMu.Lock()
	for k, e := range gkeCache {
		if !now.Before(e.until) {
			delete(gkeCache, k)
		}
	}
	if e, ok := gkeCache[key]; ok && now.Before(e.until) {
		gkeCacheMu.Unlock()
		return e.token, nil
	}
	if until, ok := gkeFailed[key]; ok {
		if now.Before(until) {
			gkeCacheMu.Unlock()
			return "", errors.New("k8sconn: gcp token endpoint recently failed, retrying shortly")
		}
		delete(gkeFailed, key)
	}
	if call, ok := gkeFlight[key]; ok {
		gkeCacheMu.Unlock()
		select {
		case <-call.done:
			return call.token, call.err
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	call := &gkeCall{done: make(chan struct{})}
	gkeFlight[key] = call
	gen := gkeGen[key]
	gkeCacheMu.Unlock()

	tok, ttl, err := gkeMint(ctx, c, now, timeout, maxBody)

	gkeCacheMu.Lock()
	delete(gkeFlight, key)
	switch {
	case err != nil:
		gkeFailed[key] = now.Add(GKEFailureBackoff)
	case ttl > gkeCacheMargin && gkeGen[key] == gen:
		gkeCache[key] = cachedGKEToken{token: tok, until: now.Add(ttl - gkeCacheMargin)}
	}
	gkeCacheMu.Unlock()
	call.token, call.err = tok, err
	close(call.done)
	return tok, err
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// gkeAssertion builds the signed RS256 JWT for the jwt-bearer grant.
func gkeAssertion(c GKECredentials, now time.Time) (string, error) {
	rk, err := c.rsaKey()
	if err != nil {
		return "", err
	}
	hdr := map[string]string{"alg": "RS256", "typ": "JWT"}
	if c.KeyID != "" {
		hdr["kid"] = c.KeyID
	}
	hb, _ := json.Marshal(hdr)
	// iat is backdated for clock skew; exp stays within an hour of iat, so never past the real now plus an hour.
	iat := now.Add(-gkeClockSkew)
	cb, _ := json.Marshal(map[string]any{
		"iss": c.ClientEmail, "scope": gkeScope, "aud": gkeTokenURI,
		"iat": iat.Unix(), "exp": iat.Add(gkeAssertTTL).Unix(),
	})
	signing := b64(hb) + "." + b64(cb)
	sum := sha256.Sum256([]byte(signing))
	sig, err := rsa.SignPKCS1v15(rand.Reader, rk, crypto.SHA256, sum[:])
	if err != nil {
		return "", errors.New("k8sconn: gcp assertion could not be signed")
	}
	return signing + "." + b64(sig), nil
}

// gkeMint exchanges a signed assertion for an access token. Errors carry a class only.
func gkeMint(ctx context.Context, c GKECredentials, now time.Time, timeout time.Duration, maxBody int64) (string, time.Duration, error) {
	if err := c.Validate(); err != nil {
		return "", 0, err
	}
	assertion, err := gkeAssertion(c, now)
	if err != nil {
		return "", 0, err
	}
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	if maxBody <= 0 || maxBody > defaultMaxBody {
		maxBody = defaultMaxBody
	}
	hc := &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy: nil, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, DisableKeepAlives: true,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	form := url.Values{"grant_type": {gkeGrantType}, "assertion": {assertion}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, gkeEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", 0, errors.New("k8sconn: gcp token request could not be built")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := hc.Do(req)
	if err != nil {
		return "", 0, errors.New("k8sconn: gcp token endpoint unreachable")
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil || int64(len(data)) > maxBody {
		return "", 0, errors.New("k8sconn: gcp token response unreadable or over the size cap")
	}
	if resp.StatusCode != http.StatusOK {
		return "", 0, errors.New("k8sconn: gcp token endpoint refused the key")
	}
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if json.Unmarshal(data, &out) != nil || out.AccessToken == "" || out.ExpiresIn <= 0 {
		return "", 0, errors.New("k8sconn: gcp token response is malformed")
	}
	ttl := gkeMaxTokenTTL
	if out.ExpiresIn < int64(gkeMaxTokenTTL/time.Second) {
		ttl = time.Duration(out.ExpiresIn) * time.Second
	}
	return out.AccessToken, ttl, nil
}
