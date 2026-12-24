package search

import (
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// tier is how well a hit matches; higher always wins under the default weights.
type tier int

const (
	tierNone tier = iota
	tierTypo
	tierText
	tierWords
	tierPrefix
	tierExact
)

// Weights tunes ranking. Quality inside a tier varies up to sevenfold, so tiers stay
// strict only while each weight is at least seven times the next one.
type Weights struct {
	Exact, Prefix, Words, Text, Typo int
	// UsageBoostPercent is the most a hit gains from the caller's own use.
	UsageBoostPercent int
	// UsageHalfLife halves that gain for every such period since the last use; 0 never decays.
	UsageHalfLife time.Duration
}

// DefaultWeights matches the defaults of the search.* runtime settings.
func DefaultWeights() Weights {
	// ref: b2e9a8231c94
	return Weights{Exact: 10000, Prefix: 1000, Words: 100, Text: 10, Typo: 1, UsageBoostPercent: 50, UsageHalfLife: 14 * 24 * time.Hour}
}

func (w Weights) of(t tier) float64 {
	switch t {
	case tierExact:
		return float64(w.Exact)
	case tierPrefix:
		return float64(w.Prefix)
	case tierWords:
		return float64(w.Words)
	case tierText:
		return float64(w.Text)
	}
	return float64(w.Typo)
}

type usage struct {
	uses     int
	lastUsed time.Time
}

// frecency is 0 to 1: frequency saturates, then decays with the time since the last use.
func (u usage) frecency(now time.Time, halfLife time.Duration) float64 {
	if u.uses <= 0 {
		return 0
	}
	f := math.Min(math.Log1p(float64(u.uses)), 2) / 2
	if halfLife > 0 {
		f *= math.Exp2(-math.Max(now.Sub(u.lastUsed).Hours(), 0) / halfLife.Hours())
	}
	return f
}

func score(cd candidate, t tier, u usage, w Weights, now time.Time) float64 {
	d := cd.doc
	kw, ok := kindWeight[d.Kind]
	if !ok {
		kw = 1
	}
	s := w.of(t) * kw * (0.5 + 0.5*cd.relevance/(1+cd.relevance))
	if !d.UpdatedAt.IsZero() && d.UpdatedAt.Unix() > 0 {
		ageDays := math.Max(now.Sub(d.UpdatedAt).Hours()/24, 0)
		s *= 1 + 0.3*math.Exp(-ageDays/30)
	}
	return s * (1 + float64(w.UsageBoostPercent)/100*u.frecency(now, w.UsageHalfLife))
}

// hitTier takes the best of the typed words and the parsed object, so "restrat blog"
// and "restart blog" rank the same action first.
func hitTier(cd candidate, typed []string, p Parsed) tier {
	if cd.loose {
		return tierTypo
	}
	t := titleTier(cd.doc.Title, typed)
	if len(p.Terms) == 0 {
		return t
	}
	t = max(t, titleTier(cd.doc.Title, p.Terms))
	if cd.doc.Kind == KindAction && p.Verb != "" && actionByID[cd.doc.ActionID].Verb == p.Verb {
		t = max(t, titleTier(cd.doc.Name, p.Terms))
	}
	return t
}

// titleTier grades lowercased terms against a title; tierText also covers body-only matches.
func titleTier(title string, terms []string) tier {
	if len(terms) == 0 {
		return tierText
	}
	title = strings.ToLower(title)
	spaced, dashed := strings.Join(terms, " "), strings.Join(terms, "-")
	switch {
	case title == spaced || title == dashed:
		return tierExact
	case strings.HasPrefix(title, spaced) || strings.HasPrefix(title, dashed):
		return tierPrefix
	}
	for _, t := range terms {
		if !atWordStart(title, t) {
			return tierText
		}
	}
	return tierWords
}

func atWordStart(title, term string) bool {
	if term == "" {
		return false
	}
	for from := 0; from < len(title); {
		i := strings.Index(title[from:], term)
		if i < 0 {
			return false
		}
		at := from + i
		prev, _ := utf8.DecodeLastRuneInString(title[:at])
		if at == 0 || !unicode.IsLetter(prev) && !unicode.IsDigit(prev) {
			return true
		}
		_, size := utf8.DecodeRuneInString(title[at:])
		from = at + size
	}
	return false
}

// closeDistance counts edits (a swap is one) and reports whether a is near enough to b to be offered.
func closeDistance(a, b string) (int, bool) {
	x, y := []rune(a), []rune(b)
	limit := 1 + (len(x)-1)/5
	if len(x)-len(y) > limit || len(y)-len(x) > limit {
		return 0, false
	}
	prev2, prev, cur := make([]int, len(y)+1), make([]int, len(y)+1), make([]int, len(y)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(x); i++ {
		cur[0] = i
		for j := 1; j <= len(y); j++ {
			cost := 1
			if x[i-1] == y[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
			if i > 1 && j > 1 && x[i-1] == y[j-2] && x[i-2] == y[j-1] {
				cur[j] = min(cur[j], prev2[j-2]+1)
			}
		}
		prev2, prev, cur = prev, cur, prev2
	}
	d := prev[len(y)]
	return d, d > 0 && d <= limit && d < len(x)
}

// typoable words are long enough for a near miss to mean something; CJK has no letters to mistype.
func typoable(term string) bool {
	return utf8.RuneCountInString(term) >= minTypoRunes && !hasCJK(term)
}
