package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestConfirmDatabaseNameFailsOnUnanswerableStdin(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close(); _ = w.Close() }()
	var errb bytes.Buffer
	err = confirmDatabaseName("main", "", "warn", r, &errb)
	if err == nil || !strings.Contains(err.Error(), "--confirm main") || errb.Len() != 0 {
		t.Fatalf("err = %v, prompt = %q", err, errb.String())
	}
	if code := exitCodeForError(err); code != exitValidation {
		t.Errorf("exit = %d, want %d", code, exitValidation)
	}
	if inputDisabled(strings.NewReader("main\n")) {
		t.Error("a test reader must still be prompted")
	}
}
