package buildahdriver

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeBuildah is a shell script that lists a fixed image set and logs every rmi call.
func fakeBuildah(t *testing.T, imagesJSON string) (bin, log string) {
	t.Helper()
	dir := t.TempDir()
	log = filepath.Join(dir, "calls.log")
	list := filepath.Join(dir, "images.json")
	if err := os.WriteFile(list, []byte(imagesJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	script := fmt.Sprintf("#!/bin/sh\ncase \"$1\" in\nimages) cat %q ;;\nrmi) shift; echo \"$@\" >> %q ;;\nesac\n", list, log)
	bin = filepath.Join(dir, "buildah")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil { //nolint:gosec // test fixture script
		t.Fatal(err)
	}
	return bin, log
}

func imagesFixture(now time.Time) string {
	old := now.Add(-10 * 24 * time.Hour).Format(time.RFC3339Nano)
	fresh := now.Add(-1 * time.Hour).Format(time.RFC3339Nano)
	return fmt.Sprintf(`[
 {"id":"aaa111","names":["localhost/bh-df:old"],"size":"2.5 MB","createdatraw":%q},
 {"id":"bbb222","names":["localhost/bh-df:new"],"size":"1 KB","createdatraw":%q}
]`, old, fresh)
}

func TestCacheAdminListsBuildahImages(t *testing.T) {
	bin, _ := fakeBuildah(t, imagesFixture(time.Now()))
	d := &Driver{cfg: Config{Binary: bin}}
	recs, err := d.BuildCacheRecords(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 2 {
		t.Fatalf("want 2 records, got %d", len(recs))
	}
	if recs[0].SizeBytes != 2_500_000 && recs[1].SizeBytes != 2_500_000 {
		t.Fatalf("size not parsed: %+v", recs)
	}
}

func TestCacheAdminPrunesOnlyImagesOlderThanCutoff(t *testing.T) {
	bin, log := fakeBuildah(t, imagesFixture(time.Now()))
	d := &Driver{cfg: Config{Binary: bin}}
	res, err := d.PruneBuildCacheOlderThan(context.Background(), 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Removed) != 1 || res.Removed[0] != "aaa111" {
		t.Fatalf("want only the old image removed, got %v", res.Removed)
	}
	raw, _ := os.ReadFile(log) //nolint:gosec // test temp file
	if !strings.Contains(string(raw), "aaa111") || strings.Contains(string(raw), "bbb222") {
		t.Fatalf("rmi calls wrong: %q", raw)
	}
}

func TestCacheAdminSkipsPruneWhileABuildRuns(t *testing.T) {
	bin, log := fakeBuildah(t, imagesFixture(time.Now()))
	d := &Driver{cfg: Config{Binary: bin}}
	d.running.Add(1)
	res, err := d.PruneBuildCacheOlderThan(context.Background(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Removed) != 0 {
		t.Fatalf("a running build must block pruning, removed %v", res.Removed)
	}
	if _, err := os.Stat(log); err == nil {
		t.Fatal("rmi must not run while a build is active")
	}
}
