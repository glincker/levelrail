package main

import (
	"flag"
	"fmt"
	"io"
)

// writeResult renders value in the chosen output format and returns the exit code.
func writeResult(stdout, stderr io.Writer, of outputFlags, value any, plainOut func()) int {
	// ref: 2b0918c7ecec
	if err := renderResult(stdout, of.Format, of.Query, value, func() { plainOut() }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

// setUsage makes fs print text followed by the flag defaults.
func setUsage(fs *flag.FlagSet, stderr io.Writer, text string) {
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, text)
		fs.PrintDefaults()
	}
}
