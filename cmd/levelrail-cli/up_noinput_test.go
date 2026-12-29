package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestConfirmUpNeverAsksWithNoInput(t *testing.T) {
	old := ciMode
	t.Cleanup(func() { ciMode = old })
	for name, tc := range map[string]struct {
		ci     bool
		want   bool
		prompt string
	}{
		"no input":    {ci: true, want: true},
		"interactive": {ci: false, want: false, prompt: "Proceed? [Y/n] "},
	} {
		ciMode = tc.ci
		var errb bytes.Buffer
		if got := confirmUp(strings.NewReader("n\n"), &errb); got != tc.want || errb.String() != tc.prompt {
			t.Errorf("%s: confirmUp = %v with %q, want %v with %q", name, got, errb.String(), tc.want, tc.prompt)
		}
	}
}
