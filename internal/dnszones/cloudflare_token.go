package dnszones

import (
	"context"
	"errors"
	"net/http"
	"time"
)

// cloudflareSelfCheckPath is the token self-check call; its "active" status value is
// the documented healthy state.
const cloudflareSelfCheckPath = "/user/tokens/verify"

// ErrTokenNotActive means the provider knows the token but it is not usable (expired or disabled).
var ErrTokenNotActive = errors.New("dnszones: token is not active")

// TokenVerifier is implemented by providers that can check a credential without listing anything.
type TokenVerifier interface {
	VerifyToken(ctx context.Context) error
}

type cfTokenStatus struct {
	Status    string     `json:"status"`
	ExpiresOn *time.Time `json:"expires_on"`
}

func (c *Cloudflare) tokenStatus(ctx context.Context) (cfTokenStatus, error) {
	var out cfTokenStatus
	if _, err := c.call(ctx, "GET", cloudflareSelfCheckPath, nil, &out); err != nil {
		return out, err
	}
	return out, nil
}

// VerifyToken implements TokenVerifier.
func (c *Cloudflare) VerifyToken(ctx context.Context) error {
	st, err := c.tokenStatus(ctx)
	if err != nil {
		return err
	}
	if st.Status != "active" {
		return ErrTokenNotActive
	}
	return nil
}

// ValidateCredentials implements Validator: the token self-check, then the zone list and
// one records probe. A self-check failure other than a 401 is not final, because account
// owned tokens may not answer that path, so the zone list decides.
func (c *Cloudflare) ValidateCredentials(ctx context.Context, opts ValidateOptions) ValidationResult {
	st, err := c.tokenStatus(ctx)
	if err == nil && st.Status != "active" {
		res := newValidationResult(ProviderCloudflare)
		res.Outcome, res.ExpiresAt = OutcomeInvalid, st.ExpiresOn
		res.FixHint = "Cloudflare reports this token as " + st.Status + ". Create a new token and save it again."
		return res
	}
	var ce *CloudflareError
	if err != nil && errors.As(err, &ce) && ce.Status == http.StatusUnauthorized {
		return newValidationResult(ProviderCloudflare).failed(err, "")
	}
	res := accessValidation(ctx, c, opts)
	if err == nil {
		res.ExpiresAt = st.ExpiresOn
	}
	return res
}
