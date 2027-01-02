package webhookinbox

import (
	"encoding/json"
	"net/http"
	"regexp"
	"unicode/utf8"

	"github.com/glincker/levelrail/internal/secretmask"
)

// keptHeaders are the only request headers stored and sent on to the app.
var keptHeaders = []string{
	"Content-Type", "User-Agent",
	"X-GitHub-Event", "X-GitHub-Delivery", "X-GitHub-Hook-ID",
	HeaderGitHubSignature, HeaderTimestamp, HeaderSignature,
	HeaderStripeSignature, HeaderSlackTimestamp, HeaderSlackSignature,
	HeaderStandardID, HeaderStandardTimestamp, HeaderStandardSignature,
	"X-Gitlab-Event", "X-Gitlab-Event-UUID",
}

const masked = "[masked]"

var sensitiveKey = regexp.MustCompile(`(?i)(passw|secret|token|authorization|api[_-]?key|private[_-]?key|cookie)`)

// FilterHeaders keeps the allowlisted headers.
func FilterHeaders(h http.Header) map[string][]string {
	// ref: 33adce64af9f
	out := map[string][]string{}
	for _, name := range keptHeaders {
		if v := h.Values(name); len(v) > 0 {
			out[http.CanonicalHeaderKey(name)] = v
		}
	}
	return out
}

// HeaderBytes is the total size of all request header names and values.
func HeaderBytes(h http.Header) int {
	n := 0
	for name, values := range h {
		for _, v := range values {
			n += len(name) + len(v)
		}
	}
	return n
}

// MaskHeaders hides the signatures in stored headers before they are shown.
func MaskHeaders(h map[string][]string) map[string][]string {
	signatures := map[string]bool{
		http.CanonicalHeaderKey(HeaderGitHubSignature): true,
		http.CanonicalHeaderKey(HeaderSignature):       true,
		http.CanonicalHeaderKey(HeaderStripeSignature): true,
		http.CanonicalHeaderKey(HeaderSlackSignature):  true,

		http.CanonicalHeaderKey(HeaderStandardSignature): true,
	}
	out := make(map[string][]string, len(h))
	for name, values := range h {
		if signatures[name] {
			values = []string{masked}
		}
		out[name] = values
	}
	return out
}

// MaskBody returns a payload safe to show; text is false for binary content.
func MaskBody(body []byte) (shown string, text bool) {
	if !utf8.Valid(body) {
		return "", false
	}
	var doc any
	if json.Unmarshal(body, &doc) == nil {
		if out, err := json.Marshal(maskValue(doc)); err == nil {
			body = out
		}
	}
	return secretmask.RedactText(string(body)), true
}

func maskValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, child := range t {
			if sensitiveKey.MatchString(k) {
				t[k] = masked
				continue
			}
			t[k] = maskValue(child)
		}
	case []any:
		for i, child := range t {
			t[i] = maskValue(child)
		}
	}
	return v
}
