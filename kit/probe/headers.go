package probe

import (
	"fmt"
	"net/textproto"
	"os"
	"sort"
	"strings"
)

// Bounds on a probe's request headers; unset or invalid values take the defaults.
const (
	EnvMaxHeaders         = "APP_PROBE_MAX_HEADERS"
	EnvMaxHeaderBytes     = "APP_PROBE_MAX_HEADER_BYTES"
	DefaultMaxHeaders     = 10
	DefaultMaxHeaderBytes = 1024
)

// refusedHeaders carry credentials, which would be stored in plain text, or change how the request is framed.
var refusedHeaders = map[string]string{
	"Authorization":       "the value would be stored in plain text",
	"Proxy-Authorization": "the value would be stored in plain text",
	"Cookie":              "the value would be stored in plain text",
	"Set-Cookie":          "the value would be stored in plain text",
	"X-Api-Key":           "the value would be stored in plain text",
	"X-Auth-Token":        "the value would be stored in plain text",
	"Host":                "use the host field",
	"Connection":          "the probe sets it",
	"Content-Length":      "the probe sets it",
	"Transfer-Encoding":   "the probe sets it",
	"Upgrade":             "the probe sets it",
	"Te":                  "the probe sets it",
	"Trailer":             "the probe sets it",
}

const headerNamePunct = "!#$%&'*+-.^_`|~"

func isHeaderName(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && !strings.ContainsRune(headerNamePunct, r) {
			return false
		}
	}
	return true
}

// ValidateHeaders is CheckHeaders plus the operator's size limits, applied by the control plane only.
func ValidateHeaders(headers map[string]string) error {
	maxCount, maxBytes := envInt(os.LookupEnv, EnvMaxHeaders), envInt(os.LookupEnv, EnvMaxHeaderBytes)
	if maxCount <= 0 {
		maxCount = DefaultMaxHeaders
	}
	if maxBytes <= 0 {
		maxBytes = DefaultMaxHeaderBytes
	}
	if len(headers) > maxCount {
		return fmt.Errorf("headers: at most %d are allowed (%s)", maxCount, EnvMaxHeaders)
	}
	for name, value := range headers {
		if len(name)+len(value) > maxBytes {
			return fmt.Errorf("headers: a header is longer than %d bytes (%s)", maxBytes, EnvMaxHeaderBytes)
		}
	}
	return CheckHeaders(headers)
}

// CheckHeaders refuses bad names, refused headers and control characters. Errors never carry a value.
func CheckHeaders(headers map[string]string) error {
	names := make([]string, 0, len(headers))
	for name := range headers {
		names = append(names, name)
	}
	sort.Strings(names)
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		if !isHeaderName(name) {
			return fmt.Errorf("headers: %q is not a valid header name", name)
		}
		canonical := textproto.CanonicalMIMEHeaderKey(name)
		if why, ok := refusedHeaders[canonical]; ok {
			return fmt.Errorf("headers: %s is not allowed: %s", canonical, why)
		}
		if seen[canonical] {
			return fmt.Errorf("headers: %s is set twice", canonical)
		}
		seen[canonical] = true
		value := headers[name]
		if strings.ContainsFunc(value, func(r rune) bool { return (r < ' ' && r != '\t') || r == 0x7f }) {
			return fmt.Errorf("headers: the value of %s has control characters", canonical)
		}
	}
	return nil
}
