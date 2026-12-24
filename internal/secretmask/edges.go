package secretmask

import (
	"slices"
	"strings"
)

// MaskEdges is Mask that also catches a multi-line secret s holds only in part, because the
// text was cut before or after it. extra adds values outside the registry. headCut means s
// starts at a line boundary somewhere inside a longer text.
func (r *Registry) MaskEdges(s string, headCut bool, extra ...string) string {
	// ref: 496f29a6b52f
	all, multi := slices.Clone(r.snapshot()), slices.Clone(*r.nlList.Load())
	for _, v := range extra {
		if v == "" {
			continue
		}
		forms := lineForms(v)
		all = append(all, forms...)
		if strings.Contains(v, "\n") {
			multi = append(multi, forms...)
		}
	}
	head, tail := 0, len(s)
	for _, v := range multi {
		if headCut {
			if strings.TrimSpace(s) != "" && strings.Contains(v, s) {
				return Marker
			}
			head = max(head, cutHead(v, s))
		}
		for n := min(len(v)-1, len(s)); n >= MinLength && len(s)-n < tail; n-- {
			if strings.HasSuffix(s, v[:n]) {
				tail = len(s) - n
			}
		}
	}
	// One merge over whole and partial values, so an overlap never leaves part of either.
	spans := spansOf(all, s)
	if head > 0 {
		spans = append(spans, [2]int{0, head})
	}
	if tail < len(s) {
		spans = append(spans, [2]int{tail, len(s)})
	}
	return replaceSpans(s, mergeSpans(spans))
}

// cutHead returns how many leading bytes of s are the last whole lines of v.
func cutHead(v, s string) int {
	for from := 0; ; {
		i := strings.IndexByte(v[from:], '\n')
		if i < 0 {
			return 0
		}
		from += i + 1
		rest := strings.TrimRight(v[from:], "\r\n")
		if strings.TrimSpace(rest) != "" && strings.HasPrefix(s, rest) {
			return len(rest)
		}
	}
}

// MaskEdges masks cut secrets with the process-wide registry.
func MaskEdges(s string, headCut bool, extra ...string) string {
	return shared.MaskEdges(s, headCut, extra...)
}
