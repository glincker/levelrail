package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/glincker/levelrail/internal/eventhook/eventtypes"
)

func TestGeneratedEventTypesAreCurrent(t *testing.T) {
	files, err := render(eventtypes.All())
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range files {
		got, err := os.ReadFile(filepath.Join("..", "..", path)) //nolint:gosec // generator output paths are constants
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s is stale, run: go run ./scripts/gen-sdk-events (%v)", path, err)
		}
	}
}
