package main

import (
	"os"
	"path/filepath"
	"testing"
)

// The committed file must equal a fresh extraction, so the drift test can trust it.
func TestCommittedFileIsFresh(t *testing.T) {
	root := filepath.Join("..", "..")
	body, err := render(filepath.Join(root, srcDir))
	if err != nil {
		t.Fatal(err)
	}
	cur, err := os.ReadFile(filepath.Join(root, outRel)) //nolint:gosec // repo file
	if err != nil {
		t.Fatal(err)
	}
	if string(cur) != string(body) {
		t.Fatalf("%s is stale, run: go run ./scripts/gen-clitree", outRel)
	}
}
