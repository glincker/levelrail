package secretprovider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/secretmask"
)

// azureLoginType selects the sign-in host and form encoding; it is never a stored provider type.
const azureLoginType = "azure_login"

const (
	azureAPIVersion = "7.4"
	azureScope      = "https://vault.azure.net/.default"
)

var (
	azureVaultPattern   = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]{1,22}[A-Za-z0-9]$`)
	azureSecretPattern  = lazyre.New(`^[A-Za-z0-9-]{1,127}$`)
	azureVersionPattern = lazyre.New(`^[A-Za-z0-9]{1,64}$`)
	azureTenantPattern  = lazyre.New(`^[A-Za-z0-9][A-Za-z0-9-]{0,62}(\.[A-Za-z0-9][A-Za-z0-9-]{0,62})*$`)
)

// AzureCredentials are the parts of a stored azure_key_vault token.
type AzureCredentials struct {
	TenantID, ClientID, ClientSecret string
}

// ParseAzureCredentials splits "<tenant id>:<client id>:<client secret>". The error never echoes the input.
func ParseAzureCredentials(token string) (AzureCredentials, error) {
	// ref: a76af166b663
	parts := strings.SplitN(token, ":", 3)
	if len(parts) != 3 || !azureTenantPattern.MatchString(parts[0]) || parts[1] == "" || parts[2] == "" {
		return AzureCredentials{}, errors.New("azure credentials must be <tenant id>:<client id>:<client secret>")
	}
	return AzureCredentials{TenantID: parts[0], ClientID: parts[1], ClientSecret: parts[2]}, nil
}

// parseAzureKV reads <provider>/<secret-name>[/<version>].
func parseAzureKV(rest string) (Ref, bool, error) {
	parts := strings.Split(rest, "/")
	if len(parts) < 2 || len(parts) > 3 || parts[0] == "" || !azureSecretPattern.MatchString(parts[1]) ||
		(len(parts) == 3 && !azureVersionPattern.MatchString(parts[2])) {
		return Ref{}, true, errors.New("reference must look like azkv://<provider>/<secret-name>[/<version>], letters, digits and dashes only")
	}
	ref := Ref{Type: TypeAzureKV, Provider: parts[0], Name: parts[1]}
	if len(parts) == 3 {
		ref.VersionID = parts[2]
	}
	return ref, true, nil
}

// azureToken returns a cached client credentials token, signing in when missing, expired or stale.
func (r *Resolver) azureToken(ctx context.Context, cfg Config, cred string, t Tunables) (string, error) {
	creds, err := ParseAzureCredentials(cred)
	if err != nil {
		return "", fmt.Errorf("%s: %w", cfg.Type, err)
	}
	secretmask.Add(creds.ClientSecret)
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
	form := url.Values{
		"grant_type": {"client_credentials"}, "scope": {azureScope},
		"client_id": {creds.ClientID}, "client_secret": {creds.ClientSecret},
	}
	login := cfg
	login.Type = azureLoginType
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	path := "/" + creds.TenantID + "/oauth2/v2.0/token"
	if err := r.call(ctx, login, http.MethodPost, "", path, nil, []byte(form.Encode()), t, &out); err != nil {
		return "", fmt.Errorf("%s: sign in failed, check the tenant id, client id and client secret: %w", cfg.Type, err)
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

// azureGet reads from the vault, signing in again once if the cached token is rejected.
func (r *Resolver) azureGet(ctx context.Context, cfg Config, cred, path string, query url.Values, t Tunables, out any) error {
	query.Set("api-version", azureAPIVersion)
	access, err := r.azureToken(ctx, cfg, cred, t)
	if err != nil {
		return err
	}
	err = r.call(ctx, cfg, http.MethodGet, access, path, query, nil, t, out)
	// Only 401 means a stale token; 403 is a permission answer a new sign in cannot change.
	if errors.Is(err, ErrUnauthorized) && strings.Contains(err.Error(), "(HTTP 401)") {
		r.dropIdentity(cfg.Type+"/"+cfg.Name, access)
		if access, err = r.azureToken(ctx, cfg, cred, t); err != nil {
			return err
		}
		err = r.call(ctx, cfg, http.MethodGet, access, path, query, nil, t, out)
	}
	if errors.Is(err, ErrUnauthorized) {
		return fmt.Errorf("%w; give the app registration permission to get and list secrets in this vault", err)
	}
	return err
}

func (r *Resolver) fetchAzureKV(ctx context.Context, cfg Config, token string, ref Ref, t Tunables) (string, error) {
	if !azureSecretPattern.MatchString(ref.Name) || (ref.VersionID != "" && !azureVersionPattern.MatchString(ref.VersionID)) {
		return "", fmt.Errorf("%s: secret names use letters, digits and dashes only", cfg.Type)
	}
	path := "/secrets/" + ref.Name
	if ref.VersionID != "" {
		path += "/" + ref.VersionID
	}
	var out struct {
		Value *string `json:"value"`
	}
	if err := r.azureGet(ctx, cfg, token, path, url.Values{}, t, &out); err != nil {
		return "", err
	}
	if out.Value == nil {
		return "", fmt.Errorf("%s: %w", cfg.Type, ErrNotFound)
	}
	return *out.Value, nil
}

// testAzureKV lists one secret's metadata; no value is returned by that call.
func (r *Resolver) testAzureKV(ctx context.Context, cfg Config, token string, t Tunables) error {
	return r.azureGet(ctx, cfg, token, "/secrets", url.Values{"maxresults": {"1"}}, t, nil)
}
