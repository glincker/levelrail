// Package secretmask masks known secret values in text before it is written
// to a log, audit row or stored build output.
package secretmask

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

const (
	// Marker replaces a known secret.
	Marker = "[redacted]"
	// MinLength skips short values: masking "true" or "1234" would shred ordinary text.
	MinLength = 8
	// defaultMaxPrimaries caps distinct secrets; override with APP_SECRETMASK_MAX_VALUES.
	defaultMaxPrimaries = 20000
	maxValuesEnv        = "APP_SECRETMASK_MAX_VALUES"
	// defaultMaxPerOwner caps one namespace's values, so no app can use up another's room.
	defaultMaxPerOwner = 2000
	maxPerOwnerEnv     = "APP_SECRETMASK_MAX_VALUES_PER_OWNER"
)

func envLimit(name string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(name)); err == nil && n > 0 {
		return n
	}
	return def
}

// Registry holds secret values and rewrites text that contains them.
type Registry struct {
	mu        sync.Mutex
	primaries map[string]struct{}
	// forms maps an encoded or single-line form to the primary it came from.
	forms    map[string]string
	formRefs map[string]int
	max      int
	// pinned holds unowned values, the only ones max counts; owners lists the rest, oldest first.
	pinned   map[string]struct{}
	owners   map[string][]string
	held     map[string]int
	perOwner int
	// quotaWarned holds the owners already logged as over quota.
	quotaWarned map[string]bool
	warned      atomic.Bool
	dirty       atomic.Bool
	sorted      atomic.Pointer[[]string]
	// maxNL is the longest registered value containing a newline, zero if none.
	maxNL  atomic.Int64
	nlList atomic.Pointer[[]string]
	labels labelSet
}

// New returns an empty registry.
func New() *Registry {
	r := &Registry{
		primaries: make(map[string]struct{}), forms: make(map[string]string), formRefs: make(map[string]int),
		pinned: make(map[string]struct{}), owners: make(map[string][]string), held: make(map[string]int),
		quotaWarned: make(map[string]bool),
		max:         envLimit(maxValuesEnv, defaultMaxPrimaries), perOwner: envLimit(maxPerOwnerEnv, defaultMaxPerOwner),
	}
	empty := []string{}
	r.sorted.Store(&empty)
	r.nlList.Store(&empty)
	return r
}

// Add registers a secret value; short values are ignored. The cap counts primary
// unowned values only, other forms ride along, and an unowned value is never evicted.
func (r *Registry) Add(v string) { r.addFor("", v) }

// AddOwned registers a rotating value (a minted token, a resolved reference) under owner,
// whose quota drops its oldest values so they do not pile up in the unowned cap.
func (r *Registry) AddOwned(owner, v string) { r.addFor(owner, v) }

func (r *Registry) addFor(owner, v string) {
	for _, x := range lineForms(v) {
		r.add(owner, x)
	}
}

// lineForms adds the shapes a multi-line value takes once log lines are split and rejoined:
// no trailing newline, and LF in place of CRLF (scanners strip the \r).
func lineForms(v string) []string {
	out := []string{v}
	for _, c := range []string{
		strings.TrimRight(v, "\r\n"),
		strings.ReplaceAll(v, "\r\n", "\n"),
		strings.TrimRight(strings.ReplaceAll(v, "\r\n", "\n"), "\r\n"),
	} {
		if len(c) >= MinLength && !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out
}

func (r *Registry) add(owner, v string) {
	if len(v) < MinLength {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if owner != "" {
		r.addOwned(owner, v)
		return
	}
	if _, ok := r.pinned[v]; ok {
		return
	}
	if len(r.pinned) >= r.max {
		if r.warned.CompareAndSwap(false, true) {
			slog.Warn("secretmask: registry full, new unowned secrets are not masked", slog.Int("values", len(r.pinned)))
		}
		return
	}
	r.pinned[v] = struct{}{}
	r.insert(v)
}

// addOwned never refuses a value: past the quota the owner's own oldest one makes room.
func (r *Registry) addOwned(owner, v string) {
	list := r.owners[owner]
	if i := slices.Index(list, v); i >= 0 {
		r.owners[owner] = append(slices.Delete(list, i, i+1), v)
		return
	}
	list = append(list, v)
	r.held[v]++
	r.insert(v)
	for len(list) > r.perOwner {
		old := list[0]
		list = list[1:]
		r.release(old)
		if !r.quotaWarned[owner] {
			r.quotaWarned[owner] = true
			slog.Warn("secretmask: owner quota reached, its oldest values are no longer masked",
				slog.String("owner", owner), slog.Int("quota", r.perOwner))
		}
	}
	r.owners[owner] = list
}

func (r *Registry) insert(v string) {
	if _, ok := r.primaries[v]; ok {
		return
	}
	for _, form := range derivedForms(v) {
		r.forms[form] = v
		r.formRefs[form]++
	}
	r.primaries[v] = struct{}{}
	// Sorting is deferred to the next Mask so a burst of Adds (startup preload) pays once.
	r.dirty.Store(true)
}

func (r *Registry) release(v string) {
	if r.held[v]--; r.held[v] > 0 {
		return
	}
	delete(r.held, v)
	if _, ok := r.pinned[v]; ok {
		return
	}
	for _, form := range derivedForms(v) {
		if r.formRefs[form]--; r.formRefs[form] <= 0 {
			delete(r.formRefs, form)
			delete(r.forms, form)
		}
	}
	delete(r.primaries, v)
	r.dirty.Store(true)
}

// derivedForms are the encodings tools echo (auth headers, DSNs) plus each line of a multi-line credential.
func derivedForms(v string) []string {
	out := encodedForms(v)
	for _, l := range bodyLines(v) {
		if !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	return out
}

// bodyLines are the parts of a credential that show up on their own: the secret strings of a
// JSON document, or the lines of a PEM block. PEM markers are not secret, and other multi-line
// values are only masked whole, so a lone line of one stays readable.
func bodyLines(v string) []string {
	trimmed := strings.TrimSpace(v)
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		var doc any
		if json.Unmarshal([]byte(trimmed), &doc) == nil {
			var out []string
			jsonSecrets(doc, false, v, &out)
			return out
		}
		// Unparseable, so which parts are secret is unknown: keep every line masked.
		if strings.HasPrefix(trimmed, "{") {
			return splitBody(v, v)
		}
	}
	if !strings.Contains(v, privateKeyBegin) {
		return nil
	}
	return splitBody(v, v)
}

func splitBody(v, whole string) []string {
	if !strings.Contains(v, "\n") {
		return nil
	}
	var out []string
	for _, l := range strings.Split(v, "\n") {
		l = strings.TrimSpace(l)
		if len(l) < MinLength || l == whole || strings.HasPrefix(l, "-----BEGIN") || strings.HasPrefix(l, "-----END") {
			continue
		}
		if !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	return out
}

// jsonSecrets collects the strings of doc that sit under a sensitive name or look like a secret.
func jsonSecrets(doc any, sensitive bool, whole string, out *[]string) {
	switch t := doc.(type) {
	case map[string]any:
		for k, child := range t {
			jsonSecrets(child, sensitive || sensitiveName(k), whole, out)
		}
	case []any:
		for _, child := range t {
			jsonSecrets(child, sensitive, whole, out)
		}
	case string:
		if len(t) < MinLength || t == whole || !sensitive && !looksSecret(t) {
			return
		}
		// The escaped forms are how the string reads where the document is printed as is.
		found := append([]string{t}, jsonForms(t)...)
		if strings.Contains(t, privateKeyBegin) {
			found = append(found, splitBody(t, whole)...)
		}
		for _, f := range found {
			if len(f) >= MinLength && !slices.Contains(*out, f) {
				*out = append(*out, f)
			}
		}
	}
}

var sensitiveKey = regexp.MustCompile(`(?i)authorization|^(?:auth|key|pass|pwd)$|key[_-]?data|` + secretNames)

// sensitiveName leaves out addresses such as token_uri, which are public.
func sensitiveName(k string) bool {
	l := strings.ToLower(k)
	if strings.HasSuffix(l, "uri") || strings.HasSuffix(l, "url") || strings.HasSuffix(l, "endpoint") {
		return false
	}
	return sensitiveKey.MatchString(k)
}

func looksSecret(s string) bool {
	return len(DetectShapes(s, -1)) > 0 || RedactText(s) != s
}

func (r *Registry) snapshot() []string {
	if r.dirty.Load() {
		r.mu.Lock()
		if r.dirty.Load() {
			list := make([]string, 0, len(r.primaries)+len(r.forms))
			for k := range r.primaries {
				list = append(list, k)
			}
			for k := range r.forms {
				if _, isPrimary := r.primaries[k]; !isPrimary {
					list = append(list, k)
				}
			}
			sort.Slice(list, func(i, j int) bool { return len(list[i]) > len(list[j]) })
			multi := []string{}
			for _, v := range list {
				if strings.Contains(v, "\n") {
					multi = append(multi, v)
				}
			}
			nl := 0
			if len(multi) > 0 {
				nl = len(multi[0])
			}
			r.maxNL.Store(int64(nl))
			r.nlList.Store(&multi)
			r.sorted.Store(&list)
			// Cleared only after the store so a racing Mask never sees clean with a stale list.
			r.dirty.Store(false)
		}
		r.mu.Unlock()
	}
	return *r.sorted.Load()
}

func encodedForms(v string) []string {
	forms := []string{
		base64.StdEncoding.EncodeToString([]byte(v)),
		base64.RawStdEncoding.EncodeToString([]byte(v)),
		base64.URLEncoding.EncodeToString([]byte(v)),
		base64.RawURLEncoding.EncodeToString([]byte(v)),
		url.QueryEscape(v),
		url.PathEscape(v),
	}
	forms = append(forms, jsonForms(v)...)
	out := forms[:0]
	for _, f := range forms {
		if f != v && len(f) >= MinLength {
			out = append(out, f)
		}
	}
	return out
}

// jsonForms covers a secret embedded in a JSON string: quotes, backslashes,
// control characters, HTML-safe \u003c style escapes and ASCII-only \uXXXX.
func jsonForms(v string) []string {
	plain := func(escapeHTML bool) string {
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(escapeHTML)
		if enc.Encode(v) != nil {
			return ""
		}
		out := strings.TrimSuffix(buf.String(), "\n")
		return out[1 : len(out)-1]
	}
	forms := []string{plain(false), plain(true)}
	var ascii strings.Builder
	for _, r := range plain(false) {
		switch {
		case r < 0x80:
			ascii.WriteRune(r)
		case r >= 0x10000:
			r -= 0x10000
			fmt.Fprintf(&ascii, "\\u%04x\\u%04x", 0xd800+(r>>10), 0xdc00+(r&0x3ff))
		default:
			fmt.Fprintf(&ascii, "\\u%04x", r)
		}
	}
	return append(forms, ascii.String())
}

// Mask replaces every registered value in s. Overlapping and prefix matches are
// merged into one span so no tail of a longer secret survives a shorter hit.
func (r *Registry) Mask(s string) string { return replaceSpans(s, r.mergedSpans(s)) }

func replaceSpans(s string, spans [][2]int) string {
	if len(spans) == 0 {
		return s
	}
	var b strings.Builder
	pos := 0
	for _, sp := range spans {
		b.WriteString(s[pos:sp[0]])
		b.WriteString(Marker)
		pos = sp[1]
	}
	b.WriteString(s[pos:])
	return b.String()
}

// mergedSpans returns the non-overlapping spans of s covered by registered values.
func (r *Registry) mergedSpans(s string) [][2]int {
	return spansOf(r.snapshot(), s)
}

// multiLineSpans is mergedSpans limited to values that contain a newline.
func (r *Registry) multiLineSpans(s string) [][2]int {
	r.snapshot()
	return spansOf(*r.nlList.Load(), s)
}

func spansOf(list []string, s string) [][2]int { return spansMatched(list, s, nil) }

// spansMatched is spansOf that also collects which listed values were found, when matched is not nil.
func spansMatched(list []string, s string, matched *[]string) [][2]int {
	if len(list) == 0 || s == "" {
		return nil
	}
	var spans [][2]int
	for _, v := range list {
		for from := 0; ; {
			i := strings.Index(s[from:], v)
			if i < 0 {
				break
			}
			spans = append(spans, [2]int{from + i, from + i + len(v)})
			if matched != nil && (len(*matched) == 0 || (*matched)[len(*matched)-1] != v) {
				*matched = append(*matched, v)
			}
			from += i + 1
		}
	}
	return mergeSpans(spans)
}

func mergeSpans(spans [][2]int) [][2]int {
	if len(spans) == 0 {
		return nil
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i][0] < spans[j][0] })
	merged := spans[:1]
	for _, sp := range spans[1:] {
		last := &merged[len(merged)-1]
		if sp[0] < last[1] {
			if sp[1] > last[1] {
				last[1] = sp[1]
			}
			continue
		}
		merged = append(merged, sp)
	}
	return merged
}

// maxLen is the longest registered value or form, the basis of the stream carry window.
func (r *Registry) maxLen() int {
	list := r.snapshot()
	if len(list) == 0 {
		return 0
	}
	return len(list[0])
}

// maxMultiLineLen is the longest registered value that spans lines; only such a
// value needs lines held back, and 0 means every line can be masked on its own.
func (r *Registry) maxMultiLineLen() int {
	r.snapshot()
	return int(r.maxNL.Load())
}

// Owned reports whether v is registered under owner, so it can be evicted.
func (r *Registry) Owned(owner, v string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Contains(r.owners[owner], v)
}

// Len reports how many values are registered.
func (r *Registry) Len() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.primaries)
}

var shared = New()

// Add registers v in the process-wide registry.
func Add(v string) { shared.Add(v) }

// AddOwned registers v in the process-wide registry under owner.
func AddOwned(owner, v string) { shared.AddOwned(owner, v) }

// Mask masks s with the process-wide registry.
func Mask(s string) string { return shared.Mask(s) }

// Handler wraps next so every string attribute and message is masked.
func Handler(next slog.Handler) slog.Handler { return &handler{next: next} }

type handler struct{ next slog.Handler }

func (h *handler) Enabled(ctx context.Context, l slog.Level) bool { return h.next.Enabled(ctx, l) }

func (h *handler) Handle(ctx context.Context, rec slog.Record) error {
	out := slog.NewRecord(rec.Time, rec.Level, Mask(rec.Message), rec.PC)
	rec.Attrs(func(a slog.Attr) bool {
		out.AddAttrs(maskAttr(a))
		return true
	})
	return h.next.Handle(ctx, out)
}

func (h *handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	masked := make([]slog.Attr, len(attrs))
	for i, a := range attrs {
		masked[i] = maskAttr(a)
	}
	return &handler{next: h.next.WithAttrs(masked)}
}

func (h *handler) WithGroup(name string) slog.Handler { return &handler{next: h.next.WithGroup(name)} }

func maskAttr(a slog.Attr) slog.Attr {
	v := a.Value.Resolve()
	switch v.Kind() {
	case slog.KindString:
		return slog.String(a.Key, Mask(v.String()))
	case slog.KindGroup:
		group := v.Group()
		out := make([]any, len(group))
		for i, g := range group {
			out[i] = maskAttr(g)
		}
		return slog.Group(a.Key, out...)
	case slog.KindAny:
		if err, ok := v.Any().(error); ok {
			return slog.String(a.Key, Mask(err.Error()))
		}
	}
	return slog.Attr{Key: a.Key, Value: v}
}
