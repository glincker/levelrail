package selfupgrade

import (
	"os"
	"path/filepath"
	"testing"
)

// A root file given by the operator must load with no TUF fetch: the cache dir
// is unusable, so any network path would fail.
func TestLoadTrustedRootFromFileSkipsFetch(t *testing.T) {
	p := filepath.Join(t.TempDir(), "trusted_root.json")
	if err := os.WriteFile(p, []byte(`{"mediaType":"application/vnd.dev.sigstore.trustedroot+json;version=0.1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := ResolveTrustedRoot(p, t.TempDir(), ""); got != p {
		t.Fatalf("explicit path not kept: %q", got)
	}
	if _, err := loadTrustedRootFrom("/nonexistent/tuf-cache", p); err != nil {
		t.Fatalf("load from file: %v", err)
	}
	if got := ResolveTrustedRoot("", t.TempDir(), t.TempDir()); got != "" {
		t.Fatalf("no cached root should resolve empty, got %q", got)
	}
}
