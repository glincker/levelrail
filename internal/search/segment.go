package search

import (
	"strings"
	"unicode"
)

func isCJK(r rune) bool {
	// ref: 71b8ebe2ccfc
	return r == 'ー' || unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana)
}

func isKatakana(r rune) bool { return r == 'ー' || unicode.Is(unicode.Katakana, r) }

func hasCJK(s string) bool { return strings.ContainsFunc(s, isCJK) }

// segment splits unspaced text by longest known word; unknown runs stay together.
func (c *compiled) segment(word string) []string {
	if !hasCJK(word) {
		return []string{word}
	}
	r := []rune(word)
	var out []string
	start := 0
	flush := func(end int) {
		if end > start {
			out = append(out, string(r[start:end]))
		}
	}
	for i := 0; i < len(r); {
		if n := c.longestAt(r, i); n > 0 {
			flush(i)
			out = append(out, string(r[i:i+n]))
			i += n
			start = i
			continue
		}
		if i > start && isCJK(r[i]) != isCJK(r[i-1]) {
			flush(i)
			start = i
		}
		i++
	}
	flush(len(r))
	return out
}

func (c *compiled) longestAt(r []rune, i int) int {
	for n := min(c.maxCJK, len(r)-i); n > 0; n-- {
		if c.cjk[string(r[i:i+n])] && !splitsKatakana(r, i, i+n) {
			return n
		}
	}
	return 0
}

// splitsKatakana stops a loanword matching inside a longer one (log inside blog).
func splitsKatakana(r []rune, from, to int) bool {
	before := from > 0 && isKatakana(r[from-1]) && isKatakana(r[from])
	after := to < len(r) && isKatakana(r[to]) && isKatakana(r[to-1])
	return before || after
}
