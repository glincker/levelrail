package plugin

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"sort"
	"strings"
	"unicode"

	"github.com/glincker/levelrail/internal/envredact"
)

// minEncodedSecret is the shortest secret whose encoded forms are redacted:
// shorter ones would match common words. A whole credential that short is
// still redacted by exact match.
const minEncodedSecret = 4

// cloudRedactor removes a credential from every plugin controlled string.
// It strips control and format characters first, so a secret cannot be split
// by a newline or a zero width character, then redacts, then bounds the text.
type cloudRedactor struct {
	needles   []string
	idNeedles []string
	limit     int
	inCap     int
}

func newCloudRedactor(cred []byte, limit int) *cloudRedactor {
	// ref: 4debc010bb4f
	secrets := []string{string(cred)}
	var doc any
	if json.Unmarshal(cred, &doc) == nil {
		collectJSONStrings(doc, &secrets, 0)
	}
	seen := map[string]bool{}
	r := &cloudRedactor{limit: limit}
	maxLen := 0
	add := func(n string, id bool) {
		n = stripCloudText(n)
		if n == "" || seen[n] {
			return
		}
		seen[n] = true
		r.needles = append(r.needles, n)
		if id && len(n) >= minEncodedSecret {
			r.idNeedles = append(r.idNeedles, n)
		}
		maxLen = max(maxLen, len(n))
	}
	for i, s := range secrets {
		if s == "" {
			continue
		}
		whole := i == 0
		if !whole && len(s) < minEncodedSecret {
			continue
		}
		add(s, whole)
		if len(s) < minEncodedSecret {
			continue
		}
		for _, f := range encodedForms(s) {
			add(f, whole)
		}
	}
	// Longest first so a short needle never leaves the tail of a longer one.
	sort.Slice(r.needles, func(i, j int) bool { return len(r.needles[i]) > len(r.needles[j]) })
	// The raw input is cut at a point past the output limit by more than the
	// longest needle, so a half cut secret can never reach the output.
	r.inCap = limit + 2*maxLen + 64
	return r
}

func collectJSONStrings(v any, out *[]string, depth int) {
	if depth > 8 {
		return
	}
	switch t := v.(type) {
	case string:
		*out = append(*out, t)
	case map[string]any:
		for _, x := range t {
			collectJSONStrings(x, out, depth+1)
		}
	case []any:
		for _, x := range t {
			collectJSONStrings(x, out, depth+1)
		}
	}
}

func encodedForms(s string) []string {
	b := []byte(s)
	forms := []string{
		base64.StdEncoding.EncodeToString(b), base64.URLEncoding.EncodeToString(b),
		base64.RawStdEncoding.EncodeToString(b), base64.RawURLEncoding.EncodeToString(b),
		url.QueryEscape(s), url.PathEscape(s),
		hex.EncodeToString(b), strings.ToUpper(hex.EncodeToString(b)),
	}
	if q, err := json.Marshal(s); err == nil && len(q) > 2 {
		forms = append(forms, string(q[1:len(q)-1]))
	}
	forms = append(forms, strings.ToLower(url.QueryEscape(s)))
	return forms
}

// stripCloudText drops control, format and line or paragraph separator
// characters, which are the ones used to hide or split text.
func stripCloudText(s string) string {
	s = strings.ToValidUTF8(s, "")
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == ' ' || r == ' ' {
			return -1
		}
		return r
	}, s)
}

// clean makes plugin text safe to show: strip first, redact second, bound last.
func (r *cloudRedactor) clean(s string) string {
	if len(s) > r.inCap {
		s = s[:r.inCap]
	}
	s = stripCloudText(s)
	for _, n := range r.needles {
		s = strings.ReplaceAll(s, n, envredact.Marker)
	}
	return strings.TrimSpace(truncateUTF8(s, r.limit))
}

// cleanN is clean with a tighter bound for short fields.
func (r *cloudRedactor) cleanN(s string, n int) string {
	out := r.clean(s)
	return strings.TrimSpace(truncateUTF8(out, n))
}

// leaks reports whether an identifier carries credential material. Ids are
// stored and compared, so they are refused instead of rewritten.
func (r *cloudRedactor) leaks(s string) bool {
	s = stripCloudText(s)
	for _, n := range r.idNeedles {
		if strings.Contains(s, n) {
			return true
		}
	}
	return false
}
