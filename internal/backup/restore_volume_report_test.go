package backup

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestInspectVolumeCountsRestoredFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o750); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"a.txt": "12345", "sub/b.txt": "123"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r := &RestoreRunner{VolumeMountpoint: func(context.Context, string) (string, error) { return dir, nil }}
	var v store.RestoreVerification
	reason := r.inspectVolume(context.Background(), "app", "vol", &v)
	if v.TableCount != 2 || v.RowEstimate != 8 || !strings.Contains(reason, "2 files, 8 bytes") {
		t.Fatalf("report = %+v, %q", v, reason)
	}

	r.VolumeReportMaxFiles = func(context.Context) int { return 1 }
	v = store.RestoreVerification{TableCount: -1, RowEstimate: -1}
	if reason = r.inspectVolume(context.Background(), "app", "vol", &v); v.TableCount != 1 || !strings.Contains(reason, "first 1 files") {
		t.Fatalf("capped report = %+v, %q", v, reason)
	}

	r.VolumeMountpoint = nil
	v = store.RestoreVerification{TableCount: -1, RowEstimate: -1}
	if reason = r.inspectVolume(context.Background(), "app", "vol", &v); v.TableCount != -1 || !strings.Contains(reason, "not inspected") {
		t.Fatalf("uninspected report = %+v, %q", v, reason)
	}
}
