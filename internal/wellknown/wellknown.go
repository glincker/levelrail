// Package wellknown validates and renders the files an operator can set on a
// domain without touching app code: security.txt (RFC 9116) and the iOS and
// Android app link association files.
package wellknown

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// The file kinds, named after the file they publish.
const (
	KindSecurityTxt = "security.txt"
	KindAppleApp    = "apple-app-site-association"
	KindAssetLinks  = "assetlinks.json"
)

// Kinds lists every supported kind.
func Kinds() []string { return []string{KindSecurityTxt, KindAppleApp, KindAssetLinks} }

// Valid reports whether kind is supported.
func Valid(kind string) bool { return Paths(kind) != nil }

// Paths are the request paths a kind is served on, nil for an unknown kind.
func Paths(kind string) []string {
	// ref: 75c0687d39ed
	switch kind {
	case KindSecurityTxt:
		return []string{"/.well-known/security.txt", "/security.txt"}
	case KindAppleApp:
		return []string{"/.well-known/apple-app-site-association", "/apple-app-site-association"}
	case KindAssetLinks:
		return []string{"/.well-known/assetlinks.json"}
	}
	return nil
}

// ContentType is the response type a kind is served with.
func ContentType(kind string) string {
	if kind == KindSecurityTxt {
		return "text/plain; charset=utf-8"
	}
	return "application/json"
}

// Validate checks content for kind. now decides whether a security.txt has expired.
func Validate(kind, content string, maxBytes int, now time.Time) error {
	if !Valid(kind) {
		return fmt.Errorf("unknown file %q: use one of %s", kind, strings.Join(Kinds(), ", "))
	}
	if strings.TrimSpace(content) == "" {
		return errors.New("content is required")
	}
	if len(content) > maxBytes {
		return fmt.Errorf("content is %d bytes, the limit is %d", len(content), maxBytes)
	}
	if !utf8.ValidString(content) {
		return errors.New("content must be UTF-8 text")
	}
	for _, r := range content {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			return errors.New("content must not contain control characters")
		}
	}
	switch kind {
	case KindSecurityTxt:
		return validateSecurityTxt(content, now)
	case KindAppleApp:
		return validateAppleApp(content)
	}
	return validateAssetLinks(content)
}

func validateSecurityTxt(content string, now time.Time) error {
	contacts, expires := 0, 0
	for i, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, value, ok := strings.Cut(line, ":")
		value = strings.TrimSpace(value)
		if !ok || value == "" || strings.ContainsAny(name, " \t") {
			return fmt.Errorf("line %d: expected \"Field: value\"", i+1)
		}
		switch strings.ToLower(name) {
		case "contact":
			if err := checkContact(value); err != nil {
				return fmt.Errorf("line %d: %w", i+1, err)
			}
			contacts++
		case "expires":
			at, err := time.Parse(time.RFC3339, value)
			if err != nil {
				return fmt.Errorf("line %d: Expires must look like 2027-01-31T00:00:00Z", i+1)
			}
			if !at.After(now) {
				return fmt.Errorf("line %d: Expires is in the past", i+1)
			}
			expires++
		}
	}
	if contacts == 0 {
		return errors.New("security.txt needs at least one Contact line")
	}
	if expires != 1 {
		return errors.New("security.txt needs exactly one Expires line")
	}
	return nil
}

func checkContact(v string) error {
	u, err := url.Parse(v)
	if err == nil {
		switch u.Scheme {
		case "https":
			if u.Host != "" {
				return nil
			}
		case "mailto", "tel":
			if u.Opaque != "" {
				return nil
			}
		}
	}
	return errors.New("contact must be a mailto:, tel: or https:// address")
}

// SecurityExpiry returns the Expires time of a security.txt, false when it has none.
func SecurityExpiry(content string) (time.Time, bool) {
	for _, line := range strings.Split(content, "\n") {
		name, value, ok := strings.Cut(strings.TrimSpace(line), ":")
		if ok && strings.EqualFold(name, "expires") {
			at, err := time.Parse(time.RFC3339, strings.TrimSpace(value))
			return at, err == nil
		}
	}
	return time.Time{}, false
}

// SecurityTxt holds the fields RenderSecurityTxt writes.
type SecurityTxt struct {
	Contacts           []string
	Expires            time.Time
	Policy             string
	Encryption         string
	PreferredLanguages string
}

// RenderSecurityTxt builds the file text; a bare email address becomes mailto:.
func RenderSecurityTxt(s SecurityTxt) string {
	var b strings.Builder
	line := func(name, value string) {
		// A line break in a value would add a field of its own.
		value = strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ").Replace(value))
		if value != "" {
			b.WriteString(name + ": " + value + "\n")
		}
	}
	for _, c := range s.Contacts {
		if strings.Contains(c, "@") && !strings.Contains(c, ":") {
			c = "mailto:" + c
		}
		line("Contact", c)
	}
	line("Expires", s.Expires.UTC().Format(time.RFC3339))
	line("Policy", s.Policy)
	line("Encryption", s.Encryption)
	line("Preferred-Languages", s.PreferredLanguages)
	return b.String()
}

func validateAppleApp(content string) error {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal([]byte(content), &doc); err != nil {
		return fmt.Errorf("apple-app-site-association must be a JSON object: %w", err)
	}
	for _, k := range []string{"applinks", "webcredentials", "appclips", "activitycontinuation"} {
		if _, ok := doc[k]; ok {
			return nil
		}
	}
	return errors.New("apple-app-site-association needs applinks, webcredentials, appclips or activitycontinuation")
}

func validateAssetLinks(content string) error {
	var statements []struct {
		Relation []string       `json:"relation"`
		Target   map[string]any `json:"target"`
	}
	if err := json.Unmarshal([]byte(content), &statements); err != nil {
		return fmt.Errorf("assetlinks.json must be a JSON array of statements: %w", err)
	}
	if len(statements) == 0 {
		return errors.New("assetlinks.json needs at least one statement")
	}
	for i, s := range statements {
		if len(s.Relation) == 0 || len(s.Target) == 0 {
			return fmt.Errorf("statement %d needs relation and target", i+1)
		}
	}
	return nil
}
