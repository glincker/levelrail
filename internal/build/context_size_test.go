package build

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReportContextSize(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "blob"), make([]byte, 2<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { SetContextWarnResolver(nil) })
	lines := func(dir string) []string {
		var out []string
		reportContextSize(context.Background(), Request{ContextDir: dir}, func(e ProgressEvent) { out = append(out, e.Log) })
		return out
	}

	SetContextWarnResolver(func(context.Context) int { return 1 })
	if got := lines(dir); len(got) != 2 || !strings.Contains(got[0], "blob (2.0 MB)") || !strings.Contains(got[1], ".dockerignore") {
		t.Errorf("over the threshold: %q", got)
	}
	SetContextWarnResolver(func(context.Context) int { return 0 })
	if got := lines(dir); len(got) != 1 {
		t.Errorf("warning off: %q", got)
	}
	if got := lines(filepath.Join(dir, "missing")); len(got) != 0 {
		t.Errorf("unmeasurable context: %q", got)
	}
	reportContextSize(context.Background(), Request{ContextDir: dir}, nil)
}
