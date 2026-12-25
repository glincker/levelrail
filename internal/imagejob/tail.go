package imagejob

import (
	"sync"
	"unicode/utf8"

	"github.com/glincker/levelrail/internal/secretmask"
)

// tail keeps the masked end of the output and how many bytes came before it.
type tail struct {
	mu    sync.Mutex
	limit int
	text  []byte
	start int64
	// Values of this run are hidden first, then the ones the whole platform hides.
	own, shared *secretmask.LineCarry
}

func newTail(limit int, mask *secretmask.Registry) *tail {
	// ref: 144906282bec
	return &tail{limit: limit, own: secretmask.NewLineCarryFor(mask), shared: secretmask.NewLineCarry()}
}

func (t *tail) add(stream, line string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, l := range t.own.Push(stream, line) {
		t.write(t.shared.Push(l.Stream, l.Text))
	}
}

// flush writes lines still held back because a secret could have continued on the next one.
func (t *tail) flush() {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, l := range t.own.Flush() {
		t.write(t.shared.Push(l.Stream, l.Text))
	}
	t.write(t.shared.Flush())
}

func (t *tail) write(lines []secretmask.Line) {
	for _, l := range lines {
		t.text = append(append(t.text, l.Text...), '\n')
	}
	// Cut only at twice the limit, so a chatty job does not move the whole buffer on every line.
	if len(t.text) > 2*t.limit {
		cut := t.cut()
		t.start += int64(cut)
		t.text = append(t.text[:0], t.text[cut:]...)
	}
}

// cut is the first byte of the last limit bytes, moved to the start of a character.
func (t *tail) cut() int {
	cut := max(0, len(t.text)-t.limit)
	for cut > 0 && cut < len(t.text) && !utf8.RuneStart(t.text[cut]) {
		cut++
	}
	return cut
}

func (t *tail) snapshot() (string, int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	cut := t.cut()
	return string(t.text[cut:]), t.start + int64(cut)
}
