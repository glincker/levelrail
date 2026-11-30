package domainconnect

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"time"
)

// Errors returned by state and return URL checks.
var (
	ErrBadState      = errors.New("domainconnect: state is not valid")
	ErrStateExpired  = errors.New("domainconnect: state has expired")
	ErrStateOrigin   = errors.New("domainconnect: state belongs to another origin")
	ErrReturnURL     = errors.New("domainconnect: return url is not allowed")
	minStateKeyBytes = 16
)

// Claims is what the flow token binds. The key comes from the install's
// existing derived-key facility (secrets.Manager.DeriveKey with a purpose
// string), so no new secret store exists.
type Claims struct {
	Origin string `json:"o"`
	Domain string `json:"d"`
	Nonce  string `json:"n"`
	Expiry int64  `json:"e"`
}

const stateContext = "levelrail-domainconnect-state-v1\n"

func stateMAC(key, payload []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(stateContext))
	m.Write(payload)
	return m.Sum(nil)
}

// NewNonce returns a random single-use value for a new flow.
func NewNonce() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// SignState returns payload.mac, both base64url, valid until now+ttl.
func SignState(key []byte, origin, domain, nonce string, ttl time.Duration, now time.Time) (string, error) {
	if len(key) < minStateKeyBytes {
		return "", fmt.Errorf("%w: key is missing or too short", ErrBadState)
	}
	if origin == "" || domain == "" || nonce == "" || ttl <= 0 {
		return "", fmt.Errorf("%w: origin, domain, nonce and ttl are required", ErrBadInput)
	}
	payload, err := json.Marshal(Claims{Origin: origin, Domain: domain, Nonce: nonce, Expiry: now.Add(ttl).Unix()})
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(payload) + "." + base64.RawURLEncoding.EncodeToString(stateMAC(key, payload)), nil
}

// VerifyState checks the MAC in constant time, then expiry, then that the
// token was minted for wantOrigin. The origin is never read from the request.
func VerifyState(key []byte, token, wantOrigin string, now time.Time) (Claims, error) {
	var c Claims
	if len(key) < minStateKeyBytes {
		return c, ErrBadState
	}
	var p, m string
	for i := 0; i < len(token); i++ {
		if token[i] == '.' {
			p, m = token[:i], token[i+1:]
			break
		}
	}
	payload, err1 := base64.RawURLEncoding.DecodeString(p)
	mac, err2 := base64.RawURLEncoding.DecodeString(m)
	if p == "" || err1 != nil || err2 != nil || !hmac.Equal(mac, stateMAC(key, payload)) {
		return c, ErrBadState
	}
	if err := json.Unmarshal(payload, &c); err != nil {
		return Claims{}, ErrBadState
	}
	if now.Unix() >= c.Expiry {
		return Claims{}, ErrStateExpired
	}
	if c.Origin != wantOrigin {
		return Claims{}, ErrStateOrigin
	}
	return c, nil
}

// ParseReturnURL accepts an https URL, or http on exactly localhost or
// 127.0.0.1 with any port, with no credentials. It returns the URL and its origin.
func ParseReturnURL(raw string) (*url.URL, string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Host == "" || u.Opaque != "" {
		return nil, "", ErrReturnURL
	}
	switch u.Scheme {
	case "https":
	case "http":
		if h := u.Hostname(); h != "localhost" && h != "127.0.0.1" {
			return nil, "", ErrReturnURL
		}
	default:
		return nil, "", ErrReturnURL
	}
	if u.Hostname() == "" {
		return nil, "", ErrReturnURL
	}
	return u, u.Scheme + "://" + u.Host, nil
}
