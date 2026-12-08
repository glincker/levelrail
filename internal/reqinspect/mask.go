package reqinspect

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/glincker/levelrail/internal/diagbundle"
)

// Summary is the masked list view of one captured request.
type Summary struct {
	ID         string    `json:"id"`
	At         time.Time `json:"at"`
	Method     string    `json:"method"`
	Host       string    `json:"host"`
	Path       string    `json:"path"`
	Query      string    `json:"query,omitempty"`
	Status     int       `json:"status"`
	DurationMs float64   `json:"duration_ms"`
	BodyBytes  int64     `json:"body_bytes"`
	Truncated  bool      `json:"body_truncated"`
	Upgrade    bool      `json:"upgrade,omitempty"`
	Replayed   bool      `json:"replayed,omitempty"`
	Replayable bool      `json:"replayable"`
}

// Detail adds the masked headers and body.
type Detail struct {
	Summary
	Headers  map[string][]string `json:"headers"`
	Body     string              `json:"body,omitempty"`
	BodyNote string              `json:"body_note,omitempty"`
}

// Summary returns the record without any secret value.
func (r *Record) Summary() Summary {
	// ref: b752874ada64
	return Summary{
		ID: r.ID, At: r.At, Method: r.Method, Host: maskText(r.Host), Path: maskText(r.Path), Query: maskQuery(r.RawQuery),
		Status: r.Status, DurationMs: float64(r.Duration) / float64(time.Millisecond), BodyBytes: r.BodyBytes,
		Truncated: r.Truncated, Upgrade: r.Upgrade, Replayed: r.Replayed, Replayable: r.replayRefusal() == nil,
	}
}

// Detail returns the record with masked headers and body.
func (r *Record) Detail() Detail {
	d := Detail{Summary: r.Summary(), Headers: maskHeaders(r.Header)}
	d.Body, d.BodyNote = maskBody(r.Header, r.Body, r.Truncated)
	return d
}

var (
	alwaysMasked  = []string{"authorization", "cookie", "set-cookie", "proxy-authorization"}
	secretParts   = []string{"auth", "signature", "session", "pwd", "jwt", "passphrase", "private", "hmac"}
	secretExact   = []string{"sig", "code", "otp", "pin", "pass", "pw", "x-pass", "x-pw"}
	secretSuffix  = []string{"-sig", "_sig", "-pw", "_pw", "-pass", "_pass"}
	urlHeaders    = []string{"referer", "location", "content-location", "x-original-url", "x-forwarded-uri"}
	markupTag     = regexp.MustCompile(`<[A-Za-z_][\w:.-]*(?:\s(?:"[^"]*(?:"|$)|'[^']*(?:'|$)|[^"'<>])*)?(?:>|$)`)
	markupElement = regexp.MustCompile(`<([A-Za-z_][\w:.-]*)(\s(?:"[^"]*"|'[^']*'|[^"'<>])*)?>((?:[^<]|<!\[CDATA\[(?s:.*?)(?:\]\]>|$))+)`)
	markupAttr    = regexp.MustCompile(`([A-Za-z_][\w:.-]*)(\s*=\s*)("[^"]*(?:"|$)|'[^']*(?:'|$)|[^\s"'<>]+)`)
)

func secretName(name string) bool {
	n := strings.ToLower(name)
	if diagbundle.IsSensitiveName(n) || slices.Contains(secretExact, n) || slices.Contains(alwaysMasked, n) {
		return true
	}
	if slices.ContainsFunc(secretSuffix, func(x string) bool { return strings.HasSuffix(n, x) }) {
		return true
	}
	return slices.ContainsFunc(secretParts, func(p string) bool { return strings.Contains(n, p) })
}

var valueMasker atomic.Pointer[func(string) string]

// SetValueMasker adds masking of known secret values; the API installs the process registry.
func SetValueMasker(f func(string) string) { valueMasker.Store(&f) }

func maskText(s string) string {
	if f := valueMasker.Load(); f != nil {
		s = (*f)(s)
	}
	return diagbundle.RedactText(s)
}

func maskHeaders(h http.Header) map[string][]string {
	out := make(map[string][]string, len(h))
	for name, values := range h {
		masked := make([]string, len(values))
		for i, v := range values {
			switch {
			case secretName(name):
				masked[i] = diagbundle.Redacted
			case slices.Contains(urlHeaders, strings.ToLower(name)):
				masked[i] = maskURL(v)
			default:
				masked[i] = maskText(v)
			}
		}
		out[name] = masked
	}
	return out
}

func maskURL(raw string) string {
	base, query, found := strings.Cut(raw, "?")
	base, _, _ = strings.Cut(base, "#")
	if !found {
		return maskText(base)
	}
	return maskText(base) + "?" + maskQuery(query)
}

func looksJSON(s string) bool {
	s = strings.TrimSpace(s)
	return strings.HasPrefix(s, "{") || strings.HasPrefix(s, "[")
}

// maskField masks one value, which may itself be a JSON document such as a form's payload field.
func maskField(v string) string {
	if !looksJSON(v) {
		return maskText(v)
	}
	if out, ok := maskJSON([]byte(strings.TrimSpace(v))); ok {
		return out
	}
	return diagbundle.Redacted
}

// maskQuery masks a query string or urlencoded form while keeping the order of pairs.
func maskQuery(raw string) string {
	if raw == "" {
		return ""
	}
	pairs := strings.Split(raw, "&")
	for i, pair := range pairs {
		name, value, found := strings.Cut(pair, "=")
		if !found {
			pairs[i] = maskText(pair)
			continue
		}
		decodedName, err := url.QueryUnescape(name)
		if err != nil {
			decodedName = name
		}
		decoded, err := url.QueryUnescape(value)
		if err != nil {
			decoded = value
		}
		switch masked := maskField(decoded); {
		case secretName(decodedName):
			pairs[i] = name + "=" + diagbundle.Redacted
		case masked != decoded:
			pairs[i] = name + "=" + masked
		}
	}
	return strings.Join(pairs, "&")
}

// maskBody renders a body for display. A body that cannot be masked reliably is left out, with a note.
func maskBody(h http.Header, body []byte, truncated bool) (text, note string) {
	if len(body) == 0 {
		if truncated {
			return "", "body was not captured: the upstream did not read it or the capture budget was full"
		}
		return "", ""
	}
	if truncated {
		note = "body is truncated"
	}
	if enc := h.Get("Content-Encoding"); enc != "" && !strings.EqualFold(enc, "identity") {
		return "", omitted("compressed body", len(body))
	}
	mediaType, params, err := mime.ParseMediaType(h.Get("Content-Type"))
	if err != nil {
		mediaType = ""
	}
	if strings.HasPrefix(mediaType, "multipart/") {
		out, ok := maskMultipart(body, params["boundary"])
		if !ok {
			return "", omitted("multipart body that could not be parsed for masking", len(body))
		}
		return out, note
	}
	valid := body
	for i := 0; truncated && i < utf8.UTFMax && len(valid) > 0 && !utf8.Valid(valid); i++ {
		valid = valid[:len(valid)-1]
	}
	if !utf8.Valid(valid) || bytes.IndexByte(valid, 0) >= 0 {
		return "", omitted("binary body", len(body))
	}
	trimmed := bytes.TrimSpace(valid)
	// JSON is recognised first: clients often send it with a form content type.
	switch {
	case strings.Contains(mediaType, "json") || looksJSON(string(trimmed)):
		out, ok := maskJSON(trimmed)
		if !ok {
			return "", omitted("JSON body that could not be parsed for masking", len(body))
		}
		return out, note
	case mediaType == "application/x-www-form-urlencoded":
		return maskQuery(string(valid)), note
	}
	return maskText(maskMarkup(string(valid))), note
}

func omitted(what string, n int) string {
	return fmt.Sprintf("%s omitted (%d bytes captured)", what, n)
}

func maskJSON(body []byte) (string, bool) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return "", false
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return "", false
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(maskValue(v)); err != nil {
		return "", false
	}
	return strings.TrimSuffix(out.String(), "\n"), true
}

func maskValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, val := range t {
			if secretName(k) && val != nil {
				t[k] = diagbundle.Redacted
				continue
			}
			t[k] = maskValue(val)
		}
	case []any:
		for i, val := range t {
			t[i] = maskValue(val)
		}
	case string:
		return maskField(t)
	}
	return v
}

func maskMultipart(body []byte, boundary string) (string, bool) {
	if boundary == "" {
		return "", false
	}
	mr := multipart.NewReader(bytes.NewReader(body), boundary)
	var out strings.Builder
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return out.String(), true
		}
		if err != nil {
			return out.String(), out.Len() > 0
		}
		data, readErr := io.ReadAll(part)
		name := part.FormName()
		switch {
		case secretName(name):
			fmt.Fprintf(&out, "%s=%s\n", name, diagbundle.Redacted)
		case part.FileName() != "" || !utf8.Valid(data):
			fmt.Fprintf(&out, "%s=[file, %d bytes]\n", name, len(data))
		default:
			fmt.Fprintf(&out, "%s=%s\n", name, maskField(string(data)))
		}
		if readErr != nil {
			return out.String(), true
		}
	}
}

// maskMarkup covers XML and HTML bodies: element text, attributes and CDATA under secret-looking names.
func maskMarkup(s string) string {
	s = markupTag.ReplaceAllStringFunc(s, func(tag string) string {
		if !namedSecret(tag) {
			return tag
		}
		return redactAttrs(tag, func(name string) bool { return name == "value" || name == "content" })
	})
	s = markupElement.ReplaceAllStringFunc(s, func(m string) string {
		g := markupElement.FindStringSubmatch(m)
		open := "<" + g[1] + g[2] + ">"
		void := strings.HasSuffix(g[2], "/") || strings.EqualFold(g[1], "input") || strings.EqualFold(g[1], "meta")
		switch {
		case secretName(g[1]) || (!void && namedSecret(g[2])):
			return open + diagbundle.Redacted
		case strings.Contains(g[3], "<![CDATA["):
			return open + maskMarkup(g[3])
		}
		return m
	})
	return redactAttrs(s, secretName)
}

// namedSecret reports whether a sibling attribute says the tag carries a secret.
func namedSecret(attrs string) bool {
	for _, g := range markupAttr.FindAllStringSubmatch(attrs, -1) {
		switch strings.ToLower(g[1]) {
		case "name", "id", "key", "type", "property":
			if secretName(strings.Trim(g[3], `"'`)) {
				return true
			}
		}
	}
	return false
}

func redactAttrs(s string, secret func(name string) bool) string {
	return markupAttr.ReplaceAllStringFunc(s, func(m string) string {
		g := markupAttr.FindStringSubmatch(m)
		if !secret(strings.ToLower(g[1])) {
			return m
		}
		return g[1] + g[2] + `"` + diagbundle.Redacted + `"`
	})
}
