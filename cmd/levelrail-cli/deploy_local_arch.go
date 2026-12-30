package main

import (
	"fmt"
	"io"
	"strings"
)

const (
	execFormatError = "exec format error"
	outputTailBytes = 8 << 10
)

// foreignPlatforms are the target platforms this computer has to imitate.
func foreignPlatforms(platform, hostArch string) []string {
	// ref: 2daa37422719
	var out []string
	for _, p := range strings.Split(platform, ",") {
		parts := strings.Split(strings.TrimSpace(p), "/")
		if len(parts) > 1 && parts[1] != hostArch {
			out = append(out, strings.TrimSpace(p))
		}
	}
	return out
}

func noteForeignBuild(w io.Writer, foreign []string, hostArch string) {
	_, _ = fmt.Fprintf(w, "note: building for %s on an %s computer is slower and some steps may fail. Leave out --build-local to build on the server.\n",
		strings.Join(foreign, ", "), hostArch)
}

// outputTail keeps the end of a build's output, where the failing step is.
type outputTail struct{ buf []byte }

func (t *outputTail) Write(p []byte) (int, error) {
	t.buf = append(t.buf, p...)
	if len(t.buf) > outputTailBytes {
		t.buf = t.buf[len(t.buf)-outputTailBytes:]
	}
	return len(p), nil
}

func (t *outputTail) explain(err error) error {
	if !strings.Contains(string(t.buf), execFormatError) {
		return err
	}
	return fmt.Errorf("%w. Likely reason: %q means a step ran a program for another processor; leave out --build-local to build on the server", err, execFormatError)
}
