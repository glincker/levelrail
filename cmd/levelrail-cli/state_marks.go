package main

import (
	"io"

	"github.com/glincker/levelrail/internal/clistyle"
)

type markState int

const (
	markIdle markState = iota
	markOK
	markWarn
	markFail
)

// outputStyler paints for a human reading w: NO_COLOR, --no-color, CI and pipes paint nothing.
func outputStyler(w io.Writer) (clistyle.Styler, bool) {
	// ref: 37bab0b58385
	lookup := rawLookupEnv
	if lookup == nil {
		lookup = func(string) (string, bool) { return "", false }
	}
	mode := clistyle.DetectMode(clistyle.Lookup(lookup), w, clistyle.Options{NoColor: noColorFlag, CI: ciMode})
	st := clistyle.New(mode, false)
	if activeTheme.Name != "" {
		st = st.WithTheme(activeTheme)
	}
	return st, clistyle.UnicodeOK(clistyle.Lookup(lookup))
}

// markText puts a state mark before a word that already says the state. Unstyled output is unchanged.
func markText(st clistyle.Styler, unicode bool, s markState, word string) string {
	if st.Mode() == clistyle.ModeNone {
		return word
	}
	marks := [...]string{markIdle: "-", markOK: "+", markWarn: "!", markFail: "x"}
	if unicode {
		marks = [...]string{markIdle: "○", markOK: "●", markWarn: "▲", markFail: "✗"}
	}
	return marks[s] + " " + word
}

func paintMark(st clistyle.Styler, s markState, text string) string {
	switch s {
	case markOK:
		return st.OK(text)
	case markWarn:
		return st.Warn(text)
	case markFail:
		return st.Fail(text)
	}
	return st.Muted(text)
}
