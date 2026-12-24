package search

import (
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// Scopes are the explicit key:value filters of a query.
type Scopes struct {
	App  string
	Env  string
	Tag  string
	Node string
}

// Parsed is the structured reading of a natural query.
type Parsed struct {
	Verb       Verb
	ObjectKind Kind
	Object     string
	Args       map[string]string
	State      State
	Since      time.Time
	// Until is set only for closed ranges such as "yesterday".
	Until  time.Time
	Terms  []string
	Scopes Scopes
	// plural is true when the kind was typed as "apps" or "databases".
	plural bool
}

// Shortest words worth typo correction. States and times apply anywhere, so they need
// more letters than leading verbs to avoid eating resource names (mail, fail).
const (
	minTypoRunes      = 4
	minTypoStateRunes = 6
)

const maxPhraseWords = 4

var (
	quotedRe   = regexp.MustCompile(`"([^"]*)"`)
	hostnameRe = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,}$`)
	cjkPunct   = strings.NewReplacer("。", " ", "、", " ", "？", " ", "！", " ", "，", " ", "：", " ", "\u3000", " ")
)

type parser struct {
	lex *compiled
	now time.Time
	p   Parsed
	// leading is true until the first non-filler word, where a verb is expected.
	leading bool
}

// Parse reads q without touching any index; now and loc resolve relative time words.
func Parse(q string, now time.Time, loc *time.Location, locale string) Parsed {
	// ref: ceb4f76ab9ea
	if loc == nil {
		loc = time.UTC
	}
	ps := parser{lex: lexiconFor(locale), now: now.In(loc), leading: true}
	var quoted []string
	rest := quotedRe.ReplaceAllStringFunc(q, func(m string) string {
		if s := strings.TrimSpace(strings.Trim(m, `"`)); s != "" {
			quoted = append(quoted, s)
		}
		return " "
	})
	words := ps.takeScopes(strings.Fields(cjkPunct.Replace(rest)))
	for _, w := range ps.lex.joinPhrases(words) {
		for _, part := range ps.lex.segment(w) {
			ps.word(part)
		}
	}
	ps.p.Terms = append(ps.p.Terms, quoted...)
	ps.finish()
	return ps.p
}

// takeScopes records key:value filters and returns the other words, lowercased.
func (ps *parser) takeScopes(tokens []string) []string {
	var words []string
	for _, tok := range tokens {
		key, val, ok := cutScope(tok)
		if !ok {
			if w := strings.Trim(strings.ToLower(tok), ".,!?;:()'¿¡«»"); w != "" {
				words = append(words, w)
			}
			continue
		}
		switch key {
		case "app":
			ps.p.Scopes.App = val
		case "env":
			ps.p.Scopes.Env = val
		case "tag":
			ps.p.Scopes.Tag = val
		case "node":
			ps.p.Scopes.Node = val
		case "kind":
			if k, known := ParseKind(val); known {
				ps.p.ObjectKind = k
			} else {
				words = append(words, strings.ToLower(tok))
			}
		}
	}
	return words
}

// word classifies one word; stopwords do not end the leading position.
func (ps *parser) word(w string) {
	if host, ok := hostname(w); ok {
		ps.setArg("domain", host)
		ps.leading = false
		return
	}
	if v, ok := ps.lex.Verbs[w]; ok {
		ps.setVerb(v, w)
	} else if s, ok := ps.lex.States[w]; ok {
		ps.p.State = s
	} else if k, ok := ps.lex.Kinds[w]; ok {
		ps.setKind(k)
		ps.p.plural = ps.p.plural || ps.lex.plural[w]
	} else if r, ok := ps.lex.Time[w]; ok {
		ps.setRange(r)
	} else if ps.lex.stop[w] {
		return
	} else if !ps.matchTypo(w) {
		ps.p.Terms = append(ps.p.Terms, w)
	}
	ps.leading = false
}

// matchTypo corrects a near miss. Verbs only in leading position, never a destructive one.
func (ps *parser) matchTypo(w string) bool {
	if hasCJK(w) || utf8.RuneCountInString(w) < minTypoRunes {
		return false
	}
	long := utf8.RuneCountInString(w) >= minTypoStateRunes
	if ps.leading {
		if v, ok := nearest(w, ps.lex.Verbs); ok && v != VerbRemove && v != VerbStop {
			ps.setVerb(v, w)
			return true
		}
	}
	if !long {
		return false
	}
	if s, ok := nearest(w, ps.lex.States); ok {
		ps.p.State = s
		return true
	}
	if r, ok := nearest(w, ps.lex.Time); ok {
		ps.setRange(r)
		return true
	}
	return false
}

// setVerb keeps the first verb, except that "show" yields to a more specific one.
func (ps *parser) setVerb(v Verb, word string) {
	switch {
	case ps.p.Verb == "" || ps.p.Verb == VerbShow:
		ps.p.Verb = v
	case ps.p.Verb != VerbDiagnose:
		ps.p.Terms = append(ps.p.Terms, word)
	case v == VerbDeploy:
		// In a question "deploy" is the thing asked about.
		ps.setKind(KindDeployment)
	}
}

func (ps *parser) setKind(k Kind) {
	if ps.p.ObjectKind == "" {
		ps.p.ObjectKind = k
	}
}

func (ps *parser) setRange(r TimeRange) {
	y, m, d := ps.now.Date()
	ps.p.Since = time.Date(y, m, d-r.Back, 0, 0, 0, 0, ps.now.Location())
	ps.p.Until = time.Time{}
	if r.Days > 0 {
		ps.p.Until = ps.p.Since.AddDate(0, 0, r.Days)
	}
}

func (ps *parser) setArg(key, val string) {
	if ps.p.Args == nil {
		ps.p.Args = map[string]string{}
	}
	ps.p.Args[key] = val
}

func (ps *parser) finish() {
	p := &ps.p
	// Adding a domain targets an app even when the noun "domain" was typed.
	if p.Verb == VerbAdd && p.Args["domain"] != "" && (p.ObjectKind == "" || p.ObjectKind == KindDomain) {
		p.ObjectKind = KindApp
	}
	switch {
	case len(p.Terms) > 0:
		p.Object = p.Terms[0]
	case p.Scopes.App != "":
		p.Object = p.Scopes.App
	}
}

// joinPhrases rewrites known multi-word phrases, longest first.
func (c *compiled) joinPhrases(words []string) []string {
	out := make([]string, 0, len(words))
	for i := 0; i < len(words); {
		n := min(maxPhraseWords, len(words)-i)
		for ; n > 1; n-- {
			if joined, ok := c.Phrases[strings.Join(words[i:i+n], " ")]; ok {
				out = append(out, joined)
				break
			}
		}
		if n <= 1 {
			out = append(out, words[i])
			n = 1
		}
		i += n
	}
	return out
}

func hostname(w string) (string, bool) {
	h := strings.TrimPrefix(strings.TrimPrefix(w, "https://"), "http://")
	h = strings.TrimSuffix(h, "/")
	return h, hostnameRe.MatchString(h)
}

// nearest returns the single value whose key is one edit from w; ambiguity matches nothing.
func nearest[V comparable](w string, words map[string]V) (V, bool) {
	var found, zero V
	ok := false
	for k, v := range words {
		if utf8.RuneCountInString(k) < minTypoRunes || hasCJK(k) || !oneEdit(w, k) {
			continue
		}
		if ok && v != found {
			return zero, false
		}
		found, ok = v, true
	}
	return found, ok
}

// oneEdit reports one insertion, deletion, substitution or adjacent swap.
func oneEdit(a, b string) bool {
	x, y := []rune(a), []rune(b)
	if len(x) > len(y) {
		x, y = y, x
	}
	if len(y)-len(x) > 1 {
		return false
	}
	i := 0
	for i < len(x) && x[i] == y[i] {
		i++
	}
	if len(x) < len(y) {
		return string(x[i:]) == string(y[i+1:])
	}
	if i == len(x) {
		return false
	}
	if string(x[i+1:]) == string(y[i+1:]) {
		return true
	}
	return i+1 < len(x) && x[i] == y[i+1] && x[i+1] == y[i] && string(x[i+2:]) == string(y[i+2:])
}
