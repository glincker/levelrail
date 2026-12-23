package plugin

import (
	"net/url"
	"strings"
	"unicode"
)

const (
	maxProviderSummary = 160
	maxProviderScopes  = 8
	maxProviderScope   = 80
	maxProviderLink    = 512
)

// ProviderLinks are the two https pages the credential dialog points an operator to.
type ProviderLinks struct {
	DocsHome    string `yaml:"docs_home" json:"docs_home"`
	ConsoleHome string `yaml:"console_home" json:"console_home"`
}

// SanitizeDisplayText drops control and format characters and collapses blanks,
// so plugin supplied text can never carry terminal or bidi tricks to a screen.
func SanitizeDisplayText(s string) string {
	// ref: 83c024461915
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.IsSpace(r):
			b.WriteRune(' ')
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r):
		default:
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// hasHiddenChars reports control or format characters, which validation refuses outright.
func hasHiddenChars(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return true
		}
	}
	return false
}

// validateProviderDisplay checks summary, links and scopes against the declared hosts.
func validateProviderDisplay(summary string, links ProviderLinks, scopes []string, hosts []string) error {
	if len(summary) > maxProviderSummary || hasHiddenChars(summary) {
		return invalid("summary must be plain text of %d characters at most", maxProviderSummary)
	}
	for name, raw := range map[string]string{"docs_home": links.DocsHome, "console_home": links.ConsoleHome} {
		if err := checkProviderLink(name, raw, hosts); err != nil {
			return err
		}
	}
	if len(scopes) > maxProviderScopes {
		return invalid("at most %d scopes", maxProviderScopes)
	}
	for _, s := range scopes {
		if strings.TrimSpace(s) == "" || len(s) > maxProviderScope || hasHiddenChars(s) {
			return invalid("a scope must be 1 to %d characters of plain text", maxProviderScope)
		}
	}
	return nil
}

func checkProviderLink(name, raw string, hosts []string) error {
	return checkHTTPSLink("links."+name, raw, hosts)
}

// checkHTTPSLink holds the one URL rule shared by links and credential mode docs.
func checkHTTPSLink(name, raw string, hosts []string) error {
	if raw == "" {
		return nil
	}
	if len(raw) > maxProviderLink || hasHiddenChars(raw) || strings.TrimSpace(raw) != raw {
		return invalid("%s is not a valid https URL", name)
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Port() != "" {
		return invalid("%s must be an https URL without credentials or a port", name)
	}
	host := strings.ToLower(u.Hostname())
	for _, h := range hosts {
		if linkHostMatches(host, h) {
			return nil
		}
	}
	return invalid("%s must be on the provider's declared outbound domain", name)
}

// linkHostMatches accepts the egress host, any name under a registrable parent of it,
// and never a bare public suffix.
func linkHostMatches(link, egress string) bool {
	labels := strings.Split(egress, ".")
	for i := 0; i+2 <= len(labels); i++ {
		anc := strings.Join(labels[i:], ".")
		if isSharedSuffix(anc) {
			continue
		}
		if link == anc || strings.HasSuffix(link, "."+anc) {
			return true
		}
	}
	return false
}

// isSharedSuffix flags two label suffixes such as co.uk that many unrelated parties share.
func isSharedSuffix(s string) bool {
	parts := strings.Split(s, ".")
	if len(parts) != 2 || len(parts[1]) != 2 {
		return false
	}
	switch parts[0] {
	case "co", "com", "org", "net", "gov", "edu", "ac", "or", "ne":
		return true
	}
	return false
}
