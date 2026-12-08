// Package ctwatch finds certificates a public Certificate Transparency search lists for a managed
// domain that this server never issued. Parsing and the diff are pure; the fetcher is injected.
package ctwatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// Cert is one logged certificate from the search result.
type Cert struct {
	ID        int64     `json:"id"`
	Serial    string    `json:"serial"`
	Names     []string  `json:"names"`
	Issuer    string    `json:"issuer"`
	NotBefore time.Time `json:"not_before"`
	NotAfter  time.Time `json:"not_after"`
}

// Finding is a logged certificate that is not in the local certificate set.
type Finding struct {
	Domain    string    `json:"domain"`
	Serial    string    `json:"serial"`
	Issuer    string    `json:"issuer,omitempty"`
	Names     []string  `json:"names,omitempty"`
	NotBefore time.Time `json:"not_before"`
	NotAfter  time.Time `json:"not_after"`
	LogID     int64     `json:"log_id,omitempty"`
}

// Fetcher returns the raw search response body for one domain.
type Fetcher interface {
	Fetch(ctx context.Context, domain string) ([]byte, error)
}

// ErrBadTemplate is returned when the source URL template cannot take a domain.
var ErrBadTemplate = errors.New("ct watch source url must be an http(s) url with one %s for the domain")

// ValidTemplate reports whether tmpl is an http(s) URL with exactly one %s.
func ValidTemplate(tmpl string) error {
	// ref: 3d223cba1065
	if strings.Count(tmpl, "%s") != 1 {
		return ErrBadTemplate
	}
	u, err := url.Parse(strings.Replace(tmpl, "%s", "example.com", 1))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return ErrBadTemplate
	}
	return nil
}

// HTTPFetcher queries the template URL with a size-capped read. Only the domain is substituted in.
type HTTPFetcher struct {
	Client   *http.Client
	Template string
	MaxBytes int64
}

// Fetch implements Fetcher.
func (f HTTPFetcher) Fetch(ctx context.Context, domain string) ([]byte, error) {
	if err := ValidTemplate(f.Template); err != nil {
		return nil, err
	}
	target := strings.Replace(f.Template, "%s", url.QueryEscape(domain), 1)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := f.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ct search: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ct search answered %d", resp.StatusCode)
	}
	limit := f.MaxBytes
	if limit <= 0 {
		return nil, errors.New("ct search response limit is not set")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read ct search: %w", err)
	}
	if int64(len(body)) > limit {
		return nil, errors.New("ct search response is larger than the limit")
	}
	return body, nil
}

// NormalizeSerial lowercases a serial and drops colons and leading zeros so hex from different tools compares equal.
func NormalizeSerial(s string) string {
	s = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), ":", ""))
	s = strings.TrimLeft(s, "0")
	if s == "" {
		return "0"
	}
	return s
}

type rawCert struct {
	ID        int64  `json:"id"`
	Serial    string `json:"serial_number"`
	NameValue string `json:"name_value"`
	CommonN   string `json:"common_name"`
	Issuer    string `json:"issuer_name"`
	NotBefore string `json:"not_before"`
	NotAfter  string `json:"not_after"`
}

var timeLayouts = []string{"2006-01-02T15:04:05", "2006-01-02T15:04:05.999999999", time.RFC3339, "2006-01-02 15:04:05"}

func parseTime(s string) (time.Time, bool) {
	for _, l := range timeLayouts {
		if t, err := time.ParseInLocation(l, strings.TrimSpace(s), time.UTC); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// Parse reads a search response, skipping rows it cannot understand. An empty body is an empty list.
func Parse(body []byte) ([]Cert, error) {
	if len(strings.TrimSpace(string(body))) == 0 {
		return nil, nil
	}
	var rows []rawCert
	if err := json.Unmarshal(body, &rows); err != nil {
		return nil, fmt.Errorf("ct search response is not a certificate list: %w", err)
	}
	out := make([]Cert, 0, len(rows))
	for _, r := range rows {
		nb, okB := parseTime(r.NotBefore)
		na, okA := parseTime(r.NotAfter)
		if r.Serial == "" || !okB || !okA {
			continue
		}
		names := splitNames(r.NameValue)
		if len(names) == 0 && r.CommonN != "" {
			names = []string{strings.ToLower(r.CommonN)}
		}
		out = append(out, Cert{ID: r.ID, Serial: NormalizeSerial(r.Serial), Names: names, Issuer: r.Issuer, NotBefore: nb, NotAfter: na})
	}
	return out, nil
}

func splitNames(v string) []string {
	var names []string
	for _, n := range strings.Split(v, "\n") {
		if n = strings.ToLower(strings.TrimSpace(n)); n != "" {
			names = append(names, n)
		}
	}
	return names
}

// Diff returns logged certificates for domain whose serial is not in known, issued after since and not yet expired.
func Diff(domain string, found []Cert, known map[string]bool, since, now time.Time) []Finding {
	var out []Finding
	seen := map[string]bool{}
	for _, c := range found {
		if known[c.Serial] || seen[c.Serial] || !c.NotAfter.After(now) || c.NotBefore.Before(since) {
			continue
		}
		seen[c.Serial] = true
		out = append(out, Finding{Domain: domain, Serial: c.Serial, Issuer: c.Issuer, Names: c.Names, NotBefore: c.NotBefore, NotAfter: c.NotAfter, LogID: c.ID})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].NotBefore.After(out[j].NotBefore) })
	return out
}

// Check fetches and diffs one domain.
func Check(ctx context.Context, f Fetcher, domain string, known map[string]bool, since, now time.Time) ([]Finding, error) {
	body, err := f.Fetch(ctx, domain)
	if err != nil {
		return nil, err
	}
	certs, err := Parse(body)
	if err != nil {
		return nil, err
	}
	return Diff(domain, certs, known, since, now), nil
}
