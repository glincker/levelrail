package secretprovider

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path"
	"strings"
)

// phaseAuthorization keeps a stored token type prefix; a bare token is a service account token.
func phaseAuthorization(token string) string {
	// ref: b0b5253b9544
	for _, p := range []string{"ServiceAccount ", "Service ", "User "} {
		if strings.HasPrefix(token, p) {
			return "Bearer " + token
		}
	}
	return "Bearer ServiceAccount " + token
}

// phaseGet reads through the public API, which only decrypts for apps with server-side encryption.
func (r *Resolver) phaseGet(ctx context.Context, cfg Config, token string, query url.Values, t Tunables, out any) error {
	err := r.get(ctx, cfg, token, "/v1/secrets/", query, t, out)
	if errors.Is(err, ErrUnauthorized) {
		return fmt.Errorf("%w; the token needs access to the app and the app needs server-side encryption (SSE) enabled", err)
	}
	return err
}

func (r *Resolver) fetchPhase(ctx context.Context, cfg Config, token string, ref Ref, t Tunables) (string, error) {
	dir, err := narrowPath(cfg.Type, cfg.Path, ref.Path)
	if err != nil {
		return "", err
	}
	var out []struct {
		Key   string  `json:"key"`
		Value *string `json:"value"`
		Path  string  `json:"path"`
	}
	q := url.Values{"app_id": {cfg.Project}, "env": {cfg.Environment}, "path": {dir}, "key": {ref.Name}}
	if err := r.phaseGet(ctx, cfg, token, q, t, &out); err != nil {
		return "", err
	}
	// The key and folder are rechecked so a widened answer never yields another secret.
	for _, s := range out {
		if s.Key == ref.Name && s.Value != nil && (s.Path == "" || path.Clean("/"+s.Path) == dir) {
			return *s.Value, nil
		}
	}
	return "", fmt.Errorf("%s: %w", cfg.Type, ErrNotFound)
}

// testPhase reads the configured folder and discards the body.
func (r *Resolver) testPhase(ctx context.Context, cfg Config, token string, t Tunables) error {
	q := url.Values{"app_id": {cfg.Project}, "env": {cfg.Environment}, "path": {path.Clean("/" + cfg.Path)}}
	return r.phaseGet(ctx, cfg, token, q, t, nil)
}
