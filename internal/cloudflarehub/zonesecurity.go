package cloudflarehub

import (
	"context"
	"net/http"
	"net/url"
)

// MinTLSVersions are the minimum TLS versions of a zone, weakest first.
var MinTLSVersions = []string{"1.0", "1.1", "1.2", "1.3"}

// HSTS is the strict transport security header of a zone.
type HSTS struct {
	Enabled           bool `json:"enabled"`
	MaxAge            int  `json:"max_age"`
	IncludeSubdomains bool `json:"include_subdomains"`
	Preload           bool `json:"preload"`
}

// ZoneSecurity is the transport security state the hub shows and edits.
type ZoneSecurity struct {
	SSL         string `json:"ssl"`
	AlwaysHTTPS bool   `json:"always_https"`
	HSTS        HSTS   `json:"hsts"`
	MinTLS      string `json:"min_tls"`
}

type cfSecuritySetting struct {
	ID    string `json:"id"`
	Value any    `json:"value"`
}

// ZoneSecurity reads the four security settings of a zone in one call.
func (c *Console) ZoneSecurity(ctx context.Context, zoneID string) (ZoneSecurity, error) {
	// ref: 190a24654c20
	var all []cfSecuritySetting
	if err := c.Do(ctx, http.MethodGet, "/zones/"+url.PathEscape(zoneID)+"/settings", nil, nil, &all); err != nil {
		return ZoneSecurity{}, err
	}
	var s ZoneSecurity
	for _, it := range all {
		switch it.ID {
		case "ssl":
			s.SSL, _ = it.Value.(string)
		case "always_use_https":
			s.AlwaysHTTPS = it.Value == "on"
		case "min_tls_version":
			s.MinTLS, _ = it.Value.(string)
		case "security_header":
			s.HSTS = hstsFromValue(it.Value)
		}
	}
	return s, nil
}

func hstsFromValue(v any) HSTS {
	m, _ := v.(map[string]any)
	sts, _ := m["strict_transport_security"].(map[string]any)
	var h HSTS
	h.Enabled, _ = sts["enabled"].(bool)
	if n, ok := sts["max_age"].(float64); ok {
		h.MaxAge = int(n)
	}
	h.IncludeSubdomains, _ = sts["include_subdomains"].(bool)
	h.Preload, _ = sts["preload"].(bool)
	return h
}

// SecurityPatch lists the settings to change; nil means leave as is.
type SecurityPatch struct {
	SSL         *string
	AlwaysHTTPS *bool
	MinTLS      *string
	HSTS        *HSTS
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

// ApplyZoneSecurity patches each named setting; it stops at the first failure.
func (c *Console) ApplyZoneSecurity(ctx context.Context, zoneID string, p SecurityPatch) error {
	base := "/zones/" + url.PathEscape(zoneID) + "/settings/"
	set := func(id string, value any) error {
		return c.Do(ctx, http.MethodPatch, base+id, nil, map[string]any{"value": value}, nil)
	}
	if p.SSL != nil {
		if err := set("ssl", *p.SSL); err != nil {
			return err
		}
	}
	if p.AlwaysHTTPS != nil {
		if err := set("always_use_https", onOff(*p.AlwaysHTTPS)); err != nil {
			return err
		}
	}
	if p.MinTLS != nil {
		if err := set("min_tls_version", *p.MinTLS); err != nil {
			return err
		}
	}
	if p.HSTS != nil {
		sts := map[string]any{"enabled": p.HSTS.Enabled, "max_age": p.HSTS.MaxAge, "include_subdomains": p.HSTS.IncludeSubdomains, "preload": p.HSTS.Preload}
		if err := set("security_header", map[string]any{"strict_transport_security": sts}); err != nil {
			return err
		}
	}
	return nil
}
