package secretprovider

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/secretmask"
)

// gcpLoginType selects the token host and form encoding; it is never a stored provider type.
const gcpLoginType = "gcp_login"

const (
	gcpScope     = "https://www.googleapis.com/auth/cloud-platform"
	gcpGrantType = "urn:ietf:params:oauth:grant-type:jwt-bearer"
	// The audience is fixed; a token_uri in the key file is ignored so it cannot redirect the sign in.
	gcpAudience = "https://oauth2.googleapis.com/token"
)

var (
	gcpProjectPattern = lazyre.New(`^[a-z][a-z0-9-]{4,28}[a-z0-9]$`)
	gcpSecretPattern  = lazyre.New(`^[A-Za-z0-9_-]{1,255}$`)
	gcpVersionPattern = lazyre.New(`^[A-Za-z0-9_-]{1,63}$`)
)

// GCPCredentials are the parts of a service account key file that sign a token request.
type GCPCredentials struct {
	ClientEmail string
	KeyID       string
	Key         *rsa.PrivateKey
	pem         string
}

// ParseGCPCredentials reads a service account key JSON. The error never echoes the input.
func ParseGCPCredentials(token string) (GCPCredentials, error) {
	// ref: e2d5b1120344
	bad := errors.New("google credentials must be a service account key JSON with client_email and private_key")
	var f struct {
		ClientEmail string `json:"client_email"`
		KeyID       string `json:"private_key_id"`
		PrivateKey  string `json:"private_key"`
	}
	if err := json.Unmarshal([]byte(token), &f); err != nil || f.ClientEmail == "" || f.PrivateKey == "" {
		return GCPCredentials{}, bad
	}
	block, _ := pem.Decode([]byte(f.PrivateKey))
	if block == nil {
		return GCPCredentials{}, bad
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return GCPCredentials{}, bad
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return GCPCredentials{}, bad
	}
	return GCPCredentials{ClientEmail: f.ClientEmail, KeyID: f.KeyID, Key: key, pem: f.PrivateKey}, nil
}

// parseGCPSM reads <provider>/<secret-name>[/<version>].
func parseGCPSM(rest string) (Ref, bool, error) {
	parts := strings.Split(rest, "/")
	if len(parts) < 2 || len(parts) > 3 || parts[0] == "" || !gcpSecretPattern.MatchString(parts[1]) ||
		(len(parts) == 3 && !gcpVersionPattern.MatchString(parts[2])) {
		return Ref{}, true, errors.New("reference must look like gcpsm://<provider>/<secret-name>[/<version>]")
	}
	ref := Ref{Type: TypeGCPSM, Provider: parts[0], Name: parts[1]}
	if len(parts) == 3 {
		ref.VersionID = parts[2]
	}
	return ref, true, nil
}

// gcpAssertion builds the RS256 JWT a service account exchanges for an access token.
func gcpAssertion(c GCPCredentials, now time.Time) (string, error) {
	header := map[string]string{"alg": "RS256", "typ": "JWT"}
	if c.KeyID != "" {
		header["kid"] = c.KeyID
	}
	claims := map[string]any{
		"iss": c.ClientEmail, "scope": gcpScope, "aud": gcpAudience,
		"iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
	}
	var parts []string
	for _, v := range []any{header, claims} {
		raw, err := json.Marshal(v)
		if err != nil {
			return "", err
		}
		parts = append(parts, base64.RawURLEncoding.EncodeToString(raw))
	}
	signing := strings.Join(parts, ".")
	sum := sha256.Sum256([]byte(signing))
	sig, err := rsa.SignPKCS1v15(rand.Reader, c.Key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return signing + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

// gcpToken returns a cached access token, signing in when missing, expired or from another key.
func (r *Resolver) gcpToken(ctx context.Context, cfg Config, cred string, t Tunables) (string, error) {
	key := cfg.Type + "/" + cfg.Name
	cached := func() (string, bool) {
		r.mu.Lock()
		defer r.mu.Unlock()
		e, ok := r.idents[key]
		if ok && e.cred == cred && r.now().Before(e.expires) {
			return e.access, true
		}
		return "", false
	}
	if a, ok := cached(); ok {
		return a, nil
	}
	r.loginMu.Lock()
	defer r.loginMu.Unlock()
	if a, ok := cached(); ok {
		return a, nil
	}
	creds, err := ParseGCPCredentials(cred)
	if err != nil {
		return "", fmt.Errorf("%s: %w", cfg.Type, err)
	}
	secretmask.Add(creds.pem)
	assertion, err := gcpAssertion(creds, r.now())
	if err != nil {
		return "", fmt.Errorf("%s: sign token request", cfg.Type)
	}
	form := url.Values{"grant_type": {gcpGrantType}, "assertion": {assertion}}
	login := cfg
	login.Type = gcpLoginType
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := r.call(ctx, login, http.MethodPost, "", "/token", nil, []byte(form.Encode()), t, &out); err != nil {
		return "", fmt.Errorf("%s: sign in failed, check the service account key and the server clock: %w", cfg.Type, err)
	}
	if out.AccessToken == "" || out.ExpiresIn <= 0 {
		return "", fmt.Errorf("%s: sign in returned no usable token", cfg.Type)
	}
	secretmask.AddOwned(cloudTokenMaskOwner(cfg), out.AccessToken)
	life := time.Duration(min(out.ExpiresIn, maxIdentityLifeSeconds)) * time.Second * 9 / 10
	r.mu.Lock()
	r.idents[key] = identEntry{cred: cred, access: out.AccessToken, expires: r.now().Add(life)}
	r.mu.Unlock()
	return out.AccessToken, nil
}

// gcpGet reads from the project, signing in again once if the cached token is rejected.
func (r *Resolver) gcpGet(ctx context.Context, cfg Config, cred, path string, query url.Values, t Tunables, out any) error {
	access, err := r.gcpToken(ctx, cfg, cred, t)
	if err != nil {
		return err
	}
	err = r.call(ctx, cfg, http.MethodGet, access, path, query, nil, t, out)
	// Only 401 means a stale token; 403 is a permission answer a new sign in cannot change.
	if errors.Is(err, ErrUnauthorized) && strings.Contains(err.Error(), "(HTTP 401)") {
		r.dropIdentity(cfg.Type+"/"+cfg.Name, access)
		if access, err = r.gcpToken(ctx, cfg, cred, t); err != nil {
			return err
		}
		err = r.call(ctx, cfg, http.MethodGet, access, path, query, nil, t, out)
	}
	if errors.Is(err, ErrUnauthorized) {
		return fmt.Errorf("%w; give the service account the Secret Manager Secret Accessor role, plus Viewer for the connection test", err)
	}
	return err
}

func (r *Resolver) fetchGCPSM(ctx context.Context, cfg Config, token string, ref Ref, t Tunables) (string, error) {
	version := ref.VersionID
	if version == "" {
		version = "latest"
	}
	if !gcpSecretPattern.MatchString(ref.Name) || !gcpVersionPattern.MatchString(version) {
		return "", fmt.Errorf("%s: invalid secret name or version", cfg.Type)
	}
	var out struct {
		Payload struct {
			Data *string `json:"data"`
		} `json:"payload"`
	}
	path := "/v1/projects/" + cfg.Project + "/secrets/" + ref.Name + "/versions/" + version + ":access"
	if err := r.gcpGet(ctx, cfg, token, path, nil, t, &out); err != nil {
		return "", err
	}
	if out.Payload.Data == nil {
		return "", fmt.Errorf("%s: %w", cfg.Type, ErrNotFound)
	}
	raw, err := base64.StdEncoding.DecodeString(*out.Payload.Data)
	if err != nil {
		return "", fmt.Errorf("%s: unexpected response shape", cfg.Type)
	}
	return string(raw), nil
}

// testGCPSM lists one secret's metadata; no value is returned by that call.
func (r *Resolver) testGCPSM(ctx context.Context, cfg Config, token string, t Tunables) error {
	return r.gcpGet(ctx, cfg, token, "/v1/projects/"+cfg.Project+"/secrets", url.Values{"pageSize": {"1"}}, t, nil)
}
