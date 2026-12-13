package credbroker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIngestWritesValuesAndRefusesBadInput(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "broker")
	if err := Ingest(strings.NewReader(`{"api":"s3cret"}`), dir); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "api")) //nolint:gosec // test temp dir
	if err != nil || string(got) != "s3cret" {
		t.Fatalf("secret file = %q, err %v", got, err)
	}
	if st, _ := os.Stat(filepath.Join(dir, "api")); st.Mode().Perm() != 0o400 {
		t.Errorf("mode = %v", st.Mode().Perm())
	}
	for _, bad := range []string{`{"../x":"v"}`, `{"A":"v"}`, `not json`, `{"api":1}`} {
		err := Ingest(strings.NewReader(bad), t.TempDir())
		if err == nil {
			t.Errorf("accepted %s", bad)
		} else if strings.Contains(err.Error(), "v\"") {
			t.Errorf("error echoes input: %v", err)
		}
	}
	if err := Ingest(strings.NewReader(strings.Repeat("x", IngestMaxBytes+10)), t.TempDir()); err == nil {
		t.Error("oversized payload accepted")
	}
}
