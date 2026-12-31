package domainconnect

import (
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/lazyre"
)

// Split of duties (ADR 091): the install never holds the signing key. It builds
// the request for the signer (BuildSignerURL). The signer builds the provider
// apply URL (BuildApplyURL), signs the query and appends sig and key last
// (AppendSignature). The install-side builders are also what the fake provider
// in tests and a self-run signer use.

// Record kinds a flow can apply.
const (
	KindApp     = "app"
	KindPreview = "preview"
)

var (
	idPattern    = lazyre.New(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
	varPattern   = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,31}$`)
	hostPattern  = lazyre.New(`^(\*\.)?([a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9_])?)(\.[a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9_])?)*$`)
	reservedKeys = map[string]bool{"domain": true, "host": true, "redirect_uri": true, "state": true, "groupid": true, "sig": true, "key": true}
)

// ApplyParams are the parts of a sync apply URL before signing.
type ApplyParams struct {
	URLSyncUX   string
	ProviderID  string
	ServiceID   string
	Domain      string // zone root
	Host        string // below the root, empty for the root
	RedirectURI string
	State       string
	GroupID     string
	Variables   map[string]string
}

func encode(s string) string {
	return strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
}

func (p ApplyParams) validate() (*url.URL, error) {
	base, err := checkURL(p.URLSyncUX)
	if err != nil {
		return nil, fmt.Errorf("%w: sync url", ErrBadInput)
	}
	if !idPattern.MatchString(p.ProviderID) || !idPattern.MatchString(p.ServiceID) {
		return nil, fmt.Errorf("%w: provider or service id", ErrBadInput)
	}
	if _, err := NormalizeDomain(p.Domain); err != nil || p.Domain != strings.ToLower(p.Domain) {
		return nil, fmt.Errorf("%w: domain", ErrBadInput)
	}
	if p.Host != "" && (len(p.Host) > 253 || !hostPattern.MatchString(p.Host)) {
		return nil, fmt.Errorf("%w: host", ErrBadInput)
	}
	if _, _, err := ParseReturnURL(p.RedirectURI); err != nil {
		return nil, fmt.Errorf("%w: redirect_uri", ErrBadInput)
	}
	for k, v := range p.Variables {
		if !varPattern.MatchString(k) || reservedKeys[strings.ToLower(k)] || len(v) > 255 {
			return nil, fmt.Errorf("%w: variable %q", ErrBadInput, k)
		}
		for _, r := range v {
			if r < 0x20 || r == 0x7f {
				return nil, fmt.Errorf("%w: variable %q has control characters", ErrBadInput, k)
			}
		}
	}
	if len(p.State) > 2048 || len(p.GroupID) > 128 {
		return nil, fmt.Errorf("%w: state or group id", ErrBadInput)
	}
	return base, nil
}

// BuildApplyURL returns the unsigned apply URL with a fixed key order:
// domain, host, redirect_uri, state, groupId, then variables sorted by name.
func BuildApplyURL(p ApplyParams) (string, error) {
	base, err := p.validate()
	if err != nil {
		return "", err
	}
	path := strings.TrimSuffix(base.EscapedPath(), "/") + "/v2/domainTemplates/providers/" +
		url.PathEscape(p.ProviderID) + "/services/" + url.PathEscape(p.ServiceID) + "/apply"
	var q []string
	add := func(k, v string) { q = append(q, k+"="+encode(v)) }
	add("domain", p.Domain)
	if p.Host != "" {
		add("host", p.Host)
	}
	add("redirect_uri", p.RedirectURI)
	if p.State != "" {
		add("state", p.State)
	}
	if p.GroupID != "" {
		add("groupId", p.GroupID)
	}
	names := make([]string, 0, len(p.Variables))
	for k := range p.Variables {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		add(k, p.Variables[k])
	}
	return base.Scheme + "://" + base.Host + path + "?" + strings.Join(q, "&"), nil
}

// SignedPayload returns the query string that is signed: everything after the question mark.
func SignedPayload(unsigned string) string {
	_, q, _ := strings.Cut(unsigned, "?")
	return q
}

// AppendSignature adds sig and key as the last parameters, as providers require.
func AppendSignature(unsigned, sig, key string) string {
	return unsigned + "&sig=" + encode(sig) + "&key=" + encode(key)
}

// SignerRequest is what the install hands to the signer. It holds no secret.
type SignerRequest struct {
	SignerURL string
	Domain    string // zone root
	Host      string
	Kind      string // KindApp or KindPreview
	IP        string
	ReturnURL string
	State     string
}

// BuildSignerURL returns the signer start URL for the browser to open.
func BuildSignerURL(r SignerRequest) (string, error) {
	base, err := url.Parse(r.SignerURL)
	if err != nil || base.Host == "" || base.User != nil || (base.Scheme != "https" && base.Scheme != "http") {
		return "", fmt.Errorf("%w: signer url", ErrBadInput)
	}
	if base.Scheme == "http" && base.Hostname() != "localhost" && base.Hostname() != "127.0.0.1" {
		return "", fmt.Errorf("%w: signer url must be https", ErrBadInput)
	}
	if r.Kind != KindApp && r.Kind != KindPreview {
		return "", fmt.Errorf("%w: kind", ErrBadInput)
	}
	if _, err := NormalizeDomain(r.Domain); err != nil || r.Domain != strings.ToLower(r.Domain) {
		return "", fmt.Errorf("%w: domain", ErrBadInput)
	}
	if r.Host != "" && (len(r.Host) > 253 || !hostPattern.MatchString(r.Host)) {
		return "", fmt.Errorf("%w: host", ErrBadInput)
	}
	if _, err := netip.ParseAddr(r.IP); err != nil {
		return "", fmt.Errorf("%w: ip", ErrBadInput)
	}
	if _, _, err := ParseReturnURL(r.ReturnURL); err != nil {
		return "", fmt.Errorf("%w: return url", ErrBadInput)
	}
	if r.State == "" || len(r.State) > 2048 {
		return "", fmt.Errorf("%w: state", ErrBadInput)
	}
	q := []string{"domain=" + encode(r.Domain)}
	if r.Host != "" {
		q = append(q, "host="+encode(r.Host))
	}
	q = append(q, "kind="+encode(r.Kind), "ip="+encode(r.IP), "return_url="+encode(r.ReturnURL), "state="+encode(r.State))
	return strings.TrimSuffix(base.String(), "/") + "/start?" + strings.Join(q, "&"), nil
}
