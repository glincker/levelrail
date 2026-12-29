package main

import (
	"encoding/json"
	"fmt"
	"io"
)

// withNext is a created resource plus the command to run after it, so people
// and agents read the same follow-up.
type withNext struct {
	value any
	next  string
}

func nextCommand(prog string, words ...string) string {
	// ref: 990c8f7cf21c
	cmd := prog
	for _, w := range words {
		cmd += " " + shellWord(w)
	}
	return cmd
}

// MarshalJSON appends "next" to the resource's own object, keeping its field order.
func (n withNext) MarshalJSON() ([]byte, error) {
	raw, err := json.Marshal(n.value)
	if err != nil || len(raw) < 2 || raw[len(raw)-1] != '}' {
		return raw, err
	}
	next, err := json.Marshal(n.next)
	if err != nil {
		return nil, err
	}
	out := raw[:len(raw)-1]
	if len(raw) > 2 {
		out = append(out, ',')
	}
	out = append(out, `"next":`...)
	return append(append(out, next...), '}'), nil
}

func printNext(w io.Writer, next string) {
	_, _ = fmt.Fprintf(w, "next: %s\n", next)
}
