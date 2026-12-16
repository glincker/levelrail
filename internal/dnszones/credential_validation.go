package dnszones

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
)

// Outcomes of a credential validation. The first five match the Access* values.
const (
	OutcomeOK          = AccessOK
	OutcomeInvalid     = AccessInvalid
	OutcomeDenied      = AccessDenied
	OutcomeUnreachable = AccessUnreachable
	OutcomeError       = AccessError
	OutcomeIPBlocked   = "ip_blocked"
	OutcomeNotEligible = "not_eligible"
	OutcomeRateLimited = "rate_limited"
)

// Access outcomes added for providers that report them.
const (
	AccessIPBlocked   = OutcomeIPBlocked
	AccessNotEligible = OutcomeNotEligible
	AccessRateLimited = OutcomeRateLimited
)

// maxValidationZoneNames caps the zone names echoed back in a result.
const maxValidationZoneNames = 20

// ValidateOptions tunes one validation run.
type ValidateOptions struct {
	// Zone is a zone id or name to probe records on; empty probes the first zone.
	Zone string
}

// ValidationResult is the typed, credential-free answer of a validation. It never
// carries provider response text: only a classified outcome and one plain hint.
type ValidationResult struct {
	Provider      string     `json:"provider"`
	Outcome       string     `json:"outcome"`
	OK            bool       `json:"ok"`
	ScopesFound   []string   `json:"scopes_found"`
	MissingScopes []string   `json:"missing_scopes"`
	ZonesVisible  int        `json:"zones_visible"`
	ZoneNames     []string   `json:"zone_names"`
	WriteProven   bool       `json:"write_proven"`
	ExpiresAt     *time.Time `json:"expires_at,omitempty"`
	FixHint       string     `json:"fix_hint"`
	HelpKey       string     `json:"help_key"`
	Retryable     bool       `json:"retryable"`
}

// Validator is implemented by providers that can check their own credential.
type Validator interface {
	ValidateCredentials(ctx context.Context, opts ValidateOptions) ValidationResult
}

// Validate uses the provider's own Validator when it has one, else the shared read-only probe.
func Validate(ctx context.Context, p Provider, opts ValidateOptions) ValidationResult {
	// ref: 8e9379c05cbd
	if v, ok := p.(Validator); ok {
		return v.ValidateCredentials(ctx, opts)
	}
	return accessValidation(ctx, p, opts)
}

// classified is a provider error reduced to what a user can act on.
type classified struct {
	outcome string
	hint    string
}

// accessValidation lists zones, then probes the records of the chosen zone.
func accessValidation(ctx context.Context, p Provider, opts ValidateOptions) ValidationResult {
	res := newValidationResult(p.Name())
	zones, err := p.ListZones(ctx)
	if err != nil {
		return res.failed(err, zoneReadNeed(p.Name()))
	}
	res.ZonesVisible = len(zones)
	for i, z := range zones {
		if i < maxValidationZoneNames {
			res.ZoneNames = append(res.ZoneNames, z.Name)
		}
	}
	res.ScopesFound = append(res.ScopesFound, zoneReadNeed(p.Name()))
	zone, ok := pickProbeZone(zones, opts.Zone)
	if !ok {
		if opts.Zone != "" {
			res.Outcome, res.OK = OutcomeError, false
			res.FixHint = "The zone you named is not visible to this credential. Check the name or grant access to it."
			return res
		}
		res.Outcome, res.OK = OutcomeOK, true
		res.FixHint = "The credential works but sees no zones yet. Grant it access to the zone you want to manage."
		return res
	}
	if _, err := p.ListRecordSets(ctx, zone); err != nil {
		out := res.failed(err, recordReadNeed(p.Name()))
		out.ScopesFound = res.ScopesFound
		out.ZonesVisible, out.ZoneNames = res.ZonesVisible, res.ZoneNames
		return out
	}
	res.ScopesFound = append(res.ScopesFound, recordReadNeed(p.Name()))
	res.Outcome, res.OK = OutcomeOK, true
	res.FixHint = "The credential works. Edit rights are confirmed on the first change."
	return res
}

func pickProbeZone(zones []Zone, ref string) (Zone, bool) {
	if ref == "" {
		if len(zones) == 0 {
			return Zone{}, false
		}
		return zones[0], true
	}
	want := NormalizeDomain(ref)
	for _, z := range zones {
		if z.ID == ref || NormalizeDomain(z.Name) == want {
			return z, true
		}
	}
	return Zone{}, false
}

func newValidationResult(provider string) ValidationResult {
	return ValidationResult{Provider: provider, ScopesFound: []string{}, MissingScopes: []string{}, ZoneNames: []string{}, HelpKey: provider}
}

// failed fills the result from a provider error. need is the permission to name when access is denied.
func (r ValidationResult) failed(err error, need string) ValidationResult {
	c := classifyProviderError(r.Provider, err)
	r.Outcome, r.OK = c.outcome, false
	if c.outcome == OutcomeDenied && need != "" {
		r.MissingScopes = []string{need}
	}
	r.Retryable = c.outcome == OutcomeUnreachable || c.outcome == OutcomeRateLimited
	r.FixHint = c.hint
	if r.FixHint == "" {
		r.FixHint = outcomeHint(r.Provider, c.outcome, need)
	}
	return r
}

// classifyProviderError maps any provider error to an outcome. Errors that carry
// provider codes are classified next to their provider; the rest by shape.
func classifyProviderError(provider string, err error) classified {
	var nc *NamecheapError
	if errors.As(err, &nc) {
		return nc.classify()
	}
	if errors.Is(err, ErrNotOnProviderDNS) {
		return classified{OutcomeError, "This domain does not use " + providerLabel(provider) + " DNS. Change its records where its name servers point."}
	}
	var he *HTTPError
	if errors.As(err, &he) {
		return classifyHTTPError(he)
	}
	if errors.Is(err, ErrTokenNotActive) {
		return classified{OutcomeInvalid, ""}
	}
	var cf *CloudflareError
	if errors.As(err, &cf) && cf.Status == http.StatusTooManyRequests {
		return classified{OutcomeRateLimited, ""}
	}
	return classified{outcome: classifyAccessError(err)}
}

func outcomeHint(provider, outcome, need string) string {
	name := providerLabel(provider)
	switch outcome {
	case OutcomeInvalid:
		return name + " rejected the credential as invalid or expired. Create a new one and save it again."
	case OutcomeDenied:
		if need != "" {
			return name + " accepted the credential but it lacks permissions. Grant " + need + " and try again."
		}
		return name + " accepted the credential but it lacks permissions. Grant read access to DNS zones and records."
	case OutcomeUnreachable:
		return name + " could not be reached in time. Check the network and try again."
	case OutcomeIPBlocked:
		return name + " blocked this server's address. Allow the address the credential names in the provider account."
	case OutcomeNotEligible:
		return "This " + name + " account is not eligible for API access yet. See the provider's API page."
	case OutcomeRateLimited:
		return name + " is rate limiting requests. Wait a few minutes and try again."
	}
	return name + " returned an unexpected answer, so the credential could not be verified."
}

var providerLabels = map[string]string{
	ProviderCloudflare: "Cloudflare", ProviderRoute53: "Route 53", ProviderGoogleCloud: "Google Cloud DNS",
	ProviderDigitalOcean: "DigitalOcean", ProviderHetzner: "Hetzner", ProviderAzure: "Azure DNS",
	ProviderPorkbun: "Porkbun", ProviderDeSEC: "deSEC", ProviderGoDaddy: "GoDaddy", ProviderNamecheap: "Namecheap", ProviderOVH: "OVHcloud", ProviderInfomaniak: "Infomaniak",
}

func providerLabel(provider string) string {
	if l, ok := providerLabels[provider]; ok {
		return l
	}
	return strings.ToUpper(provider[:min(1, len(provider))]) + provider[min(1, len(provider)):]
}
