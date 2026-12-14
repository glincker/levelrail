package cloudflarehub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

// ErrAccessJWT means the Cloudflare Access assertion is missing or does not verify.
var ErrAccessJWT = errors.New("access assertion is not valid")

const accessCertsMaxBody = 1 << 20

// AccessVerifier checks the Cf-Access-Jwt-Assertion header against a team's published keys.
type AccessVerifier struct {
	// CertsBase replaces https://<team domain>; only tests set it.
	CertsBase string
	HTTP      *http.Client
	Now       func() time.Time
}

// Verify accepts the token when its signature matches a published key, it names the audience and the team issuer, and it has not expired.
func (v AccessVerifier) Verify(ctx context.Context, raw, authDomain, aud string) error {
	// ref: 19608fde7fc5
	if raw == "" || authDomain == "" || aud == "" {
		return ErrAccessJWT
	}
	tok, err := jwt.ParseSigned(raw, []jose.SignatureAlgorithm{jose.RS256, jose.ES256})
	if err != nil {
		return ErrAccessJWT
	}
	keys, err := v.keys(ctx, authDomain)
	if err != nil {
		return err
	}
	var claims jwt.Claims
	var verified bool
	for _, k := range keys.Keys {
		if tok.Claims(k, &claims) == nil {
			verified = true
			break
		}
	}
	if !verified {
		return ErrAccessJWT
	}
	now := time.Now
	if v.Now != nil {
		now = v.Now
	}
	err = claims.Validate(jwt.Expected{AnyAudience: jwt.Audience{aud}, Issuer: "https://" + strings.TrimPrefix(authDomain, "https://"), Time: now()})
	if err != nil || !slices.Contains(claims.Audience, aud) {
		return ErrAccessJWT
	}
	return nil
}

func (v AccessVerifier) keys(ctx context.Context, authDomain string) (jose.JSONWebKeySet, error) {
	base := v.CertsBase
	if base == "" {
		base = "https://" + strings.TrimPrefix(authDomain, "https://")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/cdn-cgi/access/certs", nil)
	if err != nil {
		return jose.JSONWebKeySet{}, ErrUnreachable
	}
	c := v.HTTP
	if c == nil {
		c = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := c.Do(req)
	if err != nil {
		return jose.JSONWebKeySet{}, ErrUnreachable
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, accessCertsMaxBody))
	if err != nil || resp.StatusCode != http.StatusOK {
		return jose.JSONWebKeySet{}, ErrUnreachable
	}
	var set jose.JSONWebKeySet
	if err := json.Unmarshal(raw, &set); err != nil {
		return jose.JSONWebKeySet{}, fmt.Errorf("cloudflarehub: decode access keys: %w", err)
	}
	return set, nil
}
