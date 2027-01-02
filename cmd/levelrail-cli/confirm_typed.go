package main

import (
	"fmt"
	"io"
	"strings"
)

// confirmTypedValue requires want, from --confirm or typed on a terminal, before something is destroyed.
func confirmTypedValue(want, given, warning string, stdin io.Reader, stderr io.Writer) error {
	// ref: d46d0025e4ce
	if given != "" {
		if given != want {
			return newValidationError("--confirm %q does not match %q", given, want)
		}
		return nil
	}
	if inputDisabled(stdin) {
		return newValidationError("this needs confirmation but input is disabled: pass --confirm %s", want)
	}
	_, _ = fmt.Fprintf(stderr, "%s\nType %q to confirm: ", warning, want)
	line, err := readTyped(stdin)
	if err != nil && line == "" {
		return newValidationError("read confirmation: %v", err)
	}
	if strings.TrimSpace(line) != want {
		return newValidationError("confirmation does not match %q", want)
	}
	return nil
}
