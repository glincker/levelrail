package cloudflarehub

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// OriginValidityDays are the lifetimes Cloudflare signs origin certificates for.
var OriginValidityDays = []int{7, 30, 90, 365, 730, 1095, 5475}

// SSLModes are the encryption modes of a zone, weakest first.
var SSLModes = []string{"off", "flexible", "full", "strict"}

// EdgeCert is one edge certificate pack of a zone.
type EdgeCert struct {
	ID        string   `json:"id"`
	Type      string   `json:"type"`
	Hosts     []string `json:"hosts"`
	Status    string   `json:"status"`
	Authority string   `json:"authority"`
	ExpiresAt string   `json:"expires_at"`
}

// OriginCert is one origin CA certificate as Cloudflare lists it. It never carries a key.
type OriginCert struct {
	ID        string
	Hosts     []string
	KeyType   string
	ExpiresAt time.Time
}

type cfCertPack struct {
	ID           string   `json:"id"`
	Type         string   `json:"type"`
	Hosts        []string `json:"hosts"`
	Status       string   `json:"status"`
	Authority    string   `json:"certificate_authority"`
	Certificates []struct {
		ExpiresOn string `json:"expires_on"`
	} `json:"certificates"`
}

// EdgeCerts lists the certificate packs serving a zone's edge.
func (c *Console) EdgeCerts(ctx context.Context, zoneID string) ([]EdgeCert, error) {
	// ref: c7121835a422
	packs, err := ListAll[cfCertPack](ctx, c, "/zones/"+url.PathEscape(zoneID)+"/ssl/certificate_packs", nil)
	if err != nil {
		return nil, err
	}
	out := make([]EdgeCert, 0, len(packs))
	for _, p := range packs {
		e := EdgeCert{ID: p.ID, Type: edgeCertType(p.Type), Hosts: append([]string{}, p.Hosts...), Status: p.Status, Authority: p.Authority}
		for _, cert := range p.Certificates {
			if t, ok := parseCFTime(cert.ExpiresOn); ok && (e.ExpiresAt == "" || t.Format(time.RFC3339) < e.ExpiresAt) {
				e.ExpiresAt = t.Format(time.RFC3339)
			}
		}
		out = append(out, e)
	}
	return out, nil
}

func edgeCertType(t string) string {
	switch t {
	case "universal", "advanced":
		return t
	}
	return "custom"
}

type cfOriginCert struct {
	ID          string   `json:"id"`
	Hostnames   []string `json:"hostnames"`
	RequestType string   `json:"request_type"`
	ExpiresOn   string   `json:"expires_on"`
	Certificate string   `json:"certificate"`
}

// OriginCerts lists the origin CA certificates of a zone.
func (c *Console) OriginCerts(ctx context.Context, zoneID string) ([]OriginCert, error) {
	raw, err := ListAll[cfOriginCert](ctx, c, "/certificates", url.Values{"zone_id": {zoneID}})
	if err != nil {
		return nil, err
	}
	out := make([]OriginCert, 0, len(raw))
	for _, r := range raw {
		out = append(out, toOriginCert(r))
	}
	return out, nil
}

func toOriginCert(r cfOriginCert) OriginCert {
	t, _ := parseCFTime(r.ExpiresOn)
	kt := "rsa"
	if strings.Contains(r.RequestType, "ecc") {
		kt = "ecc"
	}
	return OriginCert{ID: r.ID, Hosts: r.Hostnames, KeyType: kt, ExpiresAt: t}
}

// IssuedOriginCert is the signed certificate Cloudflare returns for a CSR.
type IssuedOriginCert struct {
	OriginCert
	CertificatePEM string
}

// CreateOriginCert has Cloudflare sign a CSR. The private key never leaves the caller.
func (c *Console) CreateOriginCert(ctx context.Context, hosts []string, keyType string, validityDays int, csrPEM string) (IssuedOriginCert, error) {
	reqType := "origin-rsa"
	if keyType == "ecc" {
		reqType = "origin-ecc"
	}
	var r cfOriginCert
	body := map[string]any{"hostnames": hosts, "requested_validity": validityDays, "request_type": reqType, "csr": csrPEM}
	if err := c.Do(ctx, http.MethodPost, "/certificates", nil, body, &r); err != nil {
		return IssuedOriginCert{}, err
	}
	oc := toOriginCert(r)
	oc.KeyType = keyType
	return IssuedOriginCert{OriginCert: oc, CertificatePEM: r.Certificate}, nil
}

// RevokeOriginCert revokes an origin CA certificate.
func (c *Console) RevokeOriginCert(ctx context.Context, id string) error {
	return c.Do(ctx, http.MethodDelete, "/certificates/"+url.PathEscape(id), nil, nil, nil)
}

// SetSSLMode sets the zone encryption mode.
func (c *Console) SetSSLMode(ctx context.Context, zoneID, mode string) error {
	return c.Do(ctx, http.MethodPatch, "/zones/"+url.PathEscape(zoneID)+"/settings/ssl", nil, map[string]string{"value": mode}, nil)
}

// parseCFTime reads the timestamp layouts Cloudflare uses for certificate expiry.
func parseCFTime(s string) (time.Time, bool) {
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05 -0700 MST", "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

// CoversHost reports whether a certificate host pattern serves the hostname; a wildcard spans one label.
func CoversHost(pattern, host string) bool {
	pattern, host = strings.ToLower(pattern), strings.ToLower(host)
	if pattern == host {
		return true
	}
	if rest, ok := strings.CutPrefix(pattern, "*."); ok {
		if label, tail, found := strings.Cut(host, "."); found && label != "" && tail == rest {
			return true
		}
	}
	return false
}
