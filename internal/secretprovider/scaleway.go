package secretprovider

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/url"

	"github.com/glincker/levelrail/internal/lazyre"
)

// scalewayRegionPattern matches regions such as fr-par and nl-ams.
var scalewayRegionPattern = lazyre.New(`^[a-z]{2}-[a-z]{3}$`)

func scalewayBase(cfg Config) string {
	// ref: 21fdbe22f03f
	return "/secret-manager/v1beta1/regions/" + url.PathEscape(cfg.Region)
}

func (r *Resolver) fetchScaleway(ctx context.Context, cfg Config, token string, ref Ref, t Tunables) (string, error) {
	dir, err := narrowPath(cfg.Type, cfg.Path, ref.Path)
	if err != nil {
		return "", err
	}
	var out struct {
		Data *string `json:"data"`
	}
	q := url.Values{"project_id": {cfg.Project}, "secret_name": {ref.Name}, "secret_path": {dir}}
	if err := r.get(ctx, cfg, token, scalewayBase(cfg)+"/secrets-by-path/versions/latest_enabled/access", q, t, &out); err != nil {
		return "", err
	}
	if out.Data == nil {
		return "", fmt.Errorf("%s: %w", cfg.Type, ErrNotFound)
	}
	raw, err := base64.StdEncoding.DecodeString(*out.Data)
	if err != nil {
		return "", fmt.Errorf("%s: unexpected response shape", cfg.Type)
	}
	return string(raw), nil
}

// testScaleway lists one secret's metadata; no value is returned by that call.
func (r *Resolver) testScaleway(ctx context.Context, cfg Config, token string, t Tunables) error {
	q := url.Values{"project_id": {cfg.Project}, "page_size": {"1"}}
	return r.get(ctx, cfg, token, scalewayBase(cfg)+"/secrets", q, t, nil)
}
