package domaindoctor

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/kit/netguard"

	"github.com/glincker/levelrail/internal/probemark"
)

// Why a security header report could not read the site.
const (
	SecurityHeadersBlocked     = "blocked_address"
	SecurityHeadersUnreachable = "https_request_failed"
)

const securityHeadersMaxRedirects = 5

// SecurityHeader is one recommended reply header. Its value is never kept.
type SecurityHeader struct {
	Name    string `json:"name"`
	Present bool   `json:"present"`
	// Value is the starting value suggested for a missing header.
	Value string `json:"-"`
}

// SecurityHeaderReport says which recommended headers a domain sends over HTTPS.
type SecurityHeaderReport struct {
	Status  int
	Reason  string
	Headers []SecurityHeader
}

var recommendedHeaders = []SecurityHeader{
	{Name: "Strict-Transport-Security", Value: "max-age=31536000"},
	{Name: "Content-Security-Policy", Value: "frame-ancestors 'self'"},
	{Name: "X-Content-Type-Options", Value: "nosniff"},
	{Name: "X-Frame-Options", Value: "SAMEORIGIN"},
	{Name: "Referrer-Policy", Value: "strict-origin-when-cross-origin"},
	{Name: "Permissions-Policy", Value: "camera=(), microphone=(), geolocation=()"},
}

// NewSecurityHeaderClient dials only public addresses and follows redirects on the same host only,
// so the report is about the domain asked for.
func NewSecurityHeaderClient() *http.Client {
	// ref: 5d2448b4dcf6
	c := netguard.DefaultTrust.Wrap(netguard.NewClient())
	c.Transport = probemark.Transport(c.Transport)
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > securityHeadersMaxRedirects || req.URL.Scheme != "https" || !strings.EqualFold(req.URL.Hostname(), via[0].URL.Hostname()) {
			return http.ErrUseLastResponse
		}
		return nil
	}
	return c
}

// CheckSecurityHeaders reads https://domain/ and changes nothing. Headers is empty when Reason is set.
func CheckSecurityHeaders(ctx context.Context, client *http.Client, domain string) SecurityHeaderReport {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+domain+"/", nil)
	if err != nil {
		return SecurityHeaderReport{Reason: SecurityHeadersUnreachable}
	}
	resp, err := client.Do(req)
	if errors.Is(err, netguard.ErrBlockedAddress) {
		return SecurityHeaderReport{Reason: SecurityHeadersBlocked}
	}
	if err != nil {
		return SecurityHeaderReport{Reason: SecurityHeadersUnreachable}
	}
	defer func() { _ = resp.Body.Close() }()
	rep := SecurityHeaderReport{Status: resp.StatusCode}
	framed := strings.Contains(strings.ToLower(strings.Join(resp.Header.Values("Content-Security-Policy"), ";")), "frame-ancestors")
	for _, h := range recommendedHeaders {
		h.Present = resp.Header.Get(h.Name) != "" || h.Name == "X-Frame-Options" && framed
		rep.Headers = append(rep.Headers, h)
	}
	return rep
}
