package k8sconn

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/secretmask"
)

const (
	// aksLoginBaseURL is the only login host a tenant id may be appended to, so a crafted
	// tenant cannot aim the client secret at another host. Sovereign clouds are not supported.
	aksLoginBaseURL = "https://login.microsoftonline.com"
	// aksServerAppScope is the AKS Entra server application, the audience AKS accepts.
	aksServerAppScope = "6dae42f8-4368-4678-94ff-3960e28e3630/.default"
	aksMaxTokenTTL    = time.Hour
	aksCacheMargin    = 60 * time.Second
	aksSecretMaxLen   = 256
)

// aksLoginBase is a test seam only; production code always uses aksLoginBaseURL.
var aksLoginBase = aksLoginBaseURL

var (
	aksGUIDRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	// A verified domain: dot separated DNS labels of letters, digits and hyphens, never empty or edged by a hyphen.
	aksDomainRe = lazyre.New(`^([A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?\.)+[A-Za-z]{2,63}$`)
)

// AKSCredentials is the Entra ID service principal Levelrail mints AKS tokens with.
type AKSCredentials struct {
	TenantID string
	ClientID string
	Secret   string
}

// Validate checks shapes only, and never repeats a value in its errors.
func (c AKSCredentials) Validate() error {
	domainOK := len(c.TenantID) <= 253 && aksDomainRe.MatchString(c.TenantID)
	if !aksGUIDRe.MatchString(c.TenantID) && !domainOK {
		return errors.New("k8sconn: azure tenant id must be a guid or a verified domain")
	}
	if !aksGUIDRe.MatchString(c.ClientID) {
		return errors.New("k8sconn: azure client id must be a guid")
	}
	if c.Secret == "" || len(c.Secret) > aksSecretMaxLen || strings.ContainsFunc(c.Secret, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return errors.New("k8sconn: azure client secret is missing or not valid")
	}
	return nil
}

// MaskSecrets registers the client secret so it never reaches a log line.
func (c AKSCredentials) MaskSecrets() { secretmask.Add(c.Secret) }

// AKSHostAllowed reports whether a server URL is an AKS endpoint (.azmk8s.io or a sovereign form).
// Other names need k8s.aks_any_server_host.
func AKSHostAllowed(server string) bool {
	u, err := ParseServer(server)
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return strings.HasSuffix(h, ".azmk8s.io") || strings.HasSuffix(h, ".azmk8s.us") || strings.HasSuffix(h, ".chinacloudapi.cn")
}

func aksCacheKey(c AKSCredentials) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{c.TenantID, c.ClientID, c.Secret}, "\x00")))
	return hex.EncodeToString(sum[:])
}

type cachedAKSToken struct {
	token string
	until time.Time
}

type aksCall struct {
	done  chan struct{}
	token string
	err   error
}

// AKSFailureBackoff is how long a failed mint blocks new attempts for the same identity,
// so a failing endpoint is not hit by every request.
const AKSFailureBackoff = 5 * time.Second

var (
	aksCacheMu sync.Mutex
	aksCache   = map[string]cachedAKSToken{}
	aksFlight  = map[string]*aksCall{}
	aksFailed  = map[string]time.Time{}
	// aksGen bumps on forget, so a mint that was in flight cannot re-cache a disconnected identity.
	aksGen = map[string]uint64{}
)

// AKSForget drops one identity's cached token, for disconnect.
func AKSForget(c AKSCredentials) {
	key := aksCacheKey(c)
	aksCacheMu.Lock()
	defer aksCacheMu.Unlock()
	delete(aksCache, key)
	delete(aksFailed, key)
	aksGen[key]++
}

// AKSTokenCached reuses an access token until 60s before it expires. The key is a hash of the
// whole identity, so a rotated secret never serves a stale token. Concurrent callers for one
// identity share a single mint.
func AKSTokenCached(ctx context.Context, c AKSCredentials, now time.Time, timeout time.Duration, maxBody int64) (string, error) {
	key := aksCacheKey(c)
	aksCacheMu.Lock()
	for k, e := range aksCache {
		if !now.Before(e.until) {
			delete(aksCache, k)
		}
	}
	if e, ok := aksCache[key]; ok && now.Before(e.until) {
		aksCacheMu.Unlock()
		return e.token, nil
	}
	if until, ok := aksFailed[key]; ok {
		if now.Before(until) {
			aksCacheMu.Unlock()
			return "", errors.New("k8sconn: azure token endpoint recently failed, retrying shortly")
		}
		delete(aksFailed, key)
	}
	if call, ok := aksFlight[key]; ok {
		aksCacheMu.Unlock()
		select {
		case <-call.done:
			return call.token, call.err
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	call := &aksCall{done: make(chan struct{})}
	aksFlight[key] = call
	gen := aksGen[key]
	aksCacheMu.Unlock()

	tok, ttl, err := aksMint(ctx, c, timeout, maxBody)

	aksCacheMu.Lock()
	delete(aksFlight, key)
	switch {
	case err != nil:
		aksFailed[key] = now.Add(AKSFailureBackoff)
	case ttl > aksCacheMargin && aksGen[key] == gen:
		aksCache[key] = cachedAKSToken{token: tok, until: now.Add(ttl - aksCacheMargin)}
	}
	aksCacheMu.Unlock()
	call.token, call.err = tok, err
	close(call.done)
	return tok, err
}

// aksMint runs the client-credentials grant. Errors carry a class only, never a response body.
func aksMint(ctx context.Context, c AKSCredentials, timeout time.Duration, maxBody int64) (string, time.Duration, error) {
	if err := c.Validate(); err != nil {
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
	form := url.Values{
		"grant_type": {"client_credentials"}, "client_id": {c.ClientID},
		"client_secret": {c.Secret}, "scope": {aksServerAppScope},
	}
	endpoint := aksLoginBase + "/" + url.PathEscape(c.TenantID) + "/oauth2/v2.0/token"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", 0, errors.New("k8sconn: azure token request could not be built")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := hc.Do(req)
	if err != nil {
		return "", 0, errors.New("k8sconn: azure token endpoint unreachable")
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil || int64(len(data)) > maxBody {
		return "", 0, errors.New("k8sconn: azure token response unreadable or over the size cap")
	}
	if resp.StatusCode != http.StatusOK {
		return "", 0, errors.New("k8sconn: azure token endpoint refused the credentials")
	}
	var out struct {
		AccessToken string      `json:"access_token"`
		ExpiresIn   json.Number `json:"expires_in"`
	}
	exp, nerr := int64(0), error(nil)
	if json.Unmarshal(data, &out) == nil {
		exp, nerr = out.ExpiresIn.Int64()
	}
	if out.AccessToken == "" || nerr != nil || exp <= 0 {
		return "", 0, errors.New("k8sconn: azure token response is malformed")
	}
	ttl := aksMaxTokenTTL
	if exp < int64(aksMaxTokenTTL/time.Second) {
		ttl = time.Duration(exp) * time.Second
	}
	return out.AccessToken, ttl, nil
}
