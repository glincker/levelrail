package tui

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
)

// Run drives the real bubbletea program: it must start, quit on q and never ask the terminal for its colors or cursor.
func TestRunStartsQuitsAndSendsNoTerminalQuery(t *testing.T) {
	var out bytes.Buffer
	done := make(chan error, 1)
	opts := Options{Prog: "lr", Profile: "default", Host: "localhost:9100", Now: func() time.Time { return fixedNow }}
	go func() { done <- Run(context.Background(), newFake(), opts, strings.NewReader("q"), &out) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not quit on q")
	}
	for _, q := range []string{"\x1b]11;?", "\x1b[6n"} {
		if strings.Contains(out.String(), q) {
			t.Errorf("Run wrote the terminal query %q", q)
		}
	}
}
