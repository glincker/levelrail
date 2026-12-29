package main

import (
	"bytes"
	"flag"
	"testing"
)

func TestWriteResult(t *testing.T) {
	var stdout, stderr bytes.Buffer
	called := false
	if got := writeResult(&stdout, &stderr, outputFlags{Format: outputTable}, nil, func() { called = true }); got != exitOK || !called {
		t.Fatalf("code = %d, plain called = %v, stderr %q", got, called, stderr.String())
	}
}

func TestSetUsage(t *testing.T) {
	var out bytes.Buffer
	fs := flag.NewFlagSet("x", flag.ContinueOnError)
	fs.SetOutput(&out)
	fs.Bool("dry-run", false, "preview")
	setUsage(fs, &out, "Usage: x\n")
	fs.Usage()
	want := "Usage: x\n  -dry-run\n    \tpreview\n"
	if out.String() != want {
		t.Fatalf("usage = %q, want %q", out.String(), want)
	}
}
