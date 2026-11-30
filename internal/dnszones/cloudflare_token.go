package dnszones

import (
	"context"
	"errors"
)

// cloudflareSelfCheckPath is the token self-check call. Unverified: confirm the path and
// the "active" status value against Cloudflare's docs in the real-account proof.
const cloudflareSelfCheckPath = "/user/tokens/verify"

// ErrTokenNotActive means the provider knows the token but it is not usable (expired or disabled).
var ErrTokenNotActive = errors.New("dnszones: token is not active")

// TokenVerifier is implemented by providers that can check a credential without listing anything.
type TokenVerifier interface {
	VerifyToken(ctx context.Context) error
}

// VerifyToken implements TokenVerifier.
func (c *Cloudflare) VerifyToken(ctx context.Context) error {
	var out struct {
		Status string `json:"status"`
	}
	if _, err := c.call(ctx, "GET", cloudflareSelfCheckPath, nil, &out); err != nil {
		return err
	}
	if out.Status != "active" {
		return ErrTokenNotActive
	}
	return nil
}
