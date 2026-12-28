package secretmask

import (
	"io"
	"slices"
	"strings"
)

// Writer masks a byte stream. It holds back the last maxLen-1 bytes of each
// write so a secret split across two writes is still seen whole.
type Writer struct {
	dst   io.Writer
	reg   *Registry
	extra []string
	carry string
}

// NewWriter masks with the process-wide registry.
func NewWriter(dst io.Writer) *Writer { return &Writer{dst: dst, reg: shared} }

// NewWriterFor masks with reg.
func NewWriterFor(dst io.Writer, reg *Registry) *Writer { return &Writer{dst: dst, reg: reg} }

// NewWriterWith also masks extra, secrets only the caller knows, without registering them.
func NewWriterWith(dst io.Writer, extra []string) *Writer {
	return &Writer{dst: dst, reg: shared, extra: expand(extra)}
}

// expand adds the line and encoded shapes of each value.
func expand(values []string) []string {
	var out []string
	for _, v := range values {
		if v == "" {
			continue
		}
		for _, x := range lineForms(v) {
			out = append(append(out, x), encodedForms(x)...)
		}
	}
	return out
}

func withExtra(list, extra []string) []string {
	if len(extra) == 0 {
		return list
	}
	return append(slices.Clone(list), extra...)
}

func (w *Writer) list() []string { return withExtra(w.reg.snapshot(), w.extra) }

// Write always reports len(p) so io.Copy keeps draining even when dst fails late.
// The carry stays raw: masking it early would hide a longer secret that a shorter one sits inside.
func (w *Writer) Write(p []byte) (int, error) {
	buf := w.carry + string(p)
	// An empty registry has maxLen 0: hold nothing so output streams through.
	list := w.list()
	hold := max(0, w.reg.maxLen()-1)
	for _, v := range w.extra {
		hold = max(hold, len(v)-1)
	}
	if hold > len(buf) {
		hold = len(buf)
	}
	cut := len(buf) - hold
	for _, sp := range spansOf(list, buf) {
		if sp[0] < cut && cut < sp[1] {
			cut = sp[0]
		}
	}
	w.carry = buf[cut:]
	if cut > 0 {
		if _, err := io.WriteString(w.dst, replaceSpans(buf[:cut], spansOf(list, buf[:cut]))); err != nil {
			return len(p), err
		}
	}
	return len(p), nil
}

// Flush emits the held-back tail. Call it when the stream ends.
func (w *Writer) Flush() error {
	tail := replaceSpans(w.carry, spansOf(w.list(), w.carry))
	w.carry = ""
	if tail == "" {
		return nil
	}
	_, err := io.WriteString(w.dst, tail)
	return err
}

// Cut ends a stream that was stopped early. Unlike Flush it drops a tail that starts a secret,
// because the rest of that secret never arrived and it cannot be matched whole.
func (w *Writer) Cut() error {
	// Found on the raw carry: masking first would hide the start of a longer secret.
	list := w.list()
	head := w.carry[:cutPoint(list, w.carry)]
	tail := replaceSpans(head, spansOf(list, head))
	w.carry = ""
	if tail == "" {
		return nil
	}
	_, err := io.WriteString(w.dst, tail)
	return err
}

// CutPartial is Cut for text already read: it drops an end that starts a registered secret
// or one of extra, which lists secrets only the caller knows.
func CutPartial(s string, extra []string) string {
	return s[:cutPoint(withExtra(shared.snapshot(), expand(extra)), s)]
}

// CutHead is CutPartial for the other end: it drops a start of s that finishes a secret,
// left when a size cap removed the beginning of the text.
func CutHead(s string, extra []string) string {
	list := withExtra(shared.snapshot(), expand(extra))
	end := 0
	for _, v := range list {
		for i := 1; i <= len(v)-minPartial && len(v)-i > end; i++ {
			if strings.HasPrefix(s, v[i:]) {
				end = len(v) - i
				break
			}
		}
	}
	if end == 0 {
		return s
	}
	for _, sp := range spansOf(list, s) {
		if sp[0] < end && end < sp[1] {
			end = sp[1]
		}
	}
	return s[end:]
}

// minPartial is the shortest secret prefix worth dropping; fewer characters give nothing away.
const minPartial = 4

// cutPoint is where the earliest unfinished secret begins at the end of s, or len(s). It moves
// back over a whole secret that overlaps that point, so no head of it is left unmatched.
func cutPoint(list []string, s string) int {
	start := len(s)
	for _, v := range list {
		for i := max(0, len(s)-len(v)+1); i < start && i <= len(s)-minPartial; i++ {
			if s[i] == v[0] && strings.HasPrefix(v, s[i:]) {
				start = i
				break
			}
		}
	}
	if start == len(s) {
		return start
	}
	for _, sp := range spansOf(list, s) {
		if sp[0] < start && start < sp[1] {
			return sp[0]
		}
	}
	return start
}

// Close flushes; it does not close dst.
func (w *Writer) Close() error { return w.Flush() }
