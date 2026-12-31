package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/sourceupload"
)

func TestFetchICloudFiles(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := datalessFile
	datalessFile = func(string) bool { return true }
	t.Cleanup(func() { datalessFile = old })
	plan := sourceupload.Plan{Root: root, Files: []sourceupload.File{{Path: "a", Size: 1}}}
	var out bytes.Buffer
	ctx := context.Background()
	if err := fetchICloudFiles(ctx, &out, strings.NewReader("y\n"), true, false, plan); err != nil || !strings.Contains(out.String(), "Keep Downloaded") {
		t.Fatalf("%v %q", err, out.String())
	}
	if err := fetchICloudFiles(ctx, &out, strings.NewReader("n\n"), true, false, plan); !errors.Is(err, errICloudDeclined) {
		t.Fatalf("declined: %v", err)
	}
	plan.Files = append(plan.Files, sourceupload.File{Path: "offline", Size: 1})
	if err := fetchICloudFiles(ctx, &out, nil, false, false, plan); err == nil || !strings.Contains(err.Error(), "offline") {
		t.Fatalf("offline: %v", err)
	}
}
